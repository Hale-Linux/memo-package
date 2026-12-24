package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Hale-Linux/memo-package/updater/release"
)

const spare = 200 << 20 // left free on the disk

func validFolder(name string) bool { return release.ValidVersion(name) }
func compare(a, b string) int      { return release.Compare(a, b) }

// Fetch gets a newer Memo if there is one. That there is none, or that it cannot be
// used, is told on Out and is no error.
func (u *Updater) Fetch(ctx context.Context) error {
	version, err := u.fetch(ctx)
	var k *kept
	switch {
	case errors.As(err, &k):
		fmt.Fprintln(os.Stderr, "hale-memo-update:", k)
		t := texts[k.reason]
		u.say(event{State: "kept", Version: version, Reason: k.reason, Text: map[string]string{"tr": t[0], "en": t[1]}})
		return nil
	case err != nil:
		return err
	}
	u.say(event{State: "done", Version: version})
	return nil
}

func (u *Updater) fetch(ctx context.Context) (version string, err error) {
	have := release.VersionOf(u.path(Image))
	raw, err := os.ReadFile(u.path(KeyFile))
	if errors.Is(err, os.ErrNotExist) {
		return have, &kept{"no_key", nil}
	}
	if err != nil {
		return have, err
	}
	key, err := release.PublicKey(raw)
	if err != nil {
		return have, fmt.Errorf("%s: %w", KeyFile, err)
	}
	if u.Source == "" {
		return have, &kept{"no_source", nil}
	}
	unlock, err := u.lock()
	if err != nil {
		return have, err
	}
	defer unlock()
	st := u.state()
	for _, v := range u.versions() {
		if !slices.Contains(st.Bad, v) && (have == "" || compare(v, have) > 0) {
			have = v
			break
		}
	}

	manifest, err := u.get(ctx, u.Source)
	if err != nil {
		return have, err
	}
	signature, err := u.get(ctx, u.Source+".sig")
	if err != nil {
		return have, err
	}
	m, err := release.Open(key, manifest, signature)
	switch {
	case errors.Is(err, release.ErrSignature):
		return have, &kept{"bad_signature", err}
	case err != nil:
		return have, &kept{"bad_archive", err}
	case have != "" && compare(m.Version, have) <= 0:
		return have, &kept{"newest", nil}
	case slices.Contains(st.Bad, m.Version):
		return have, &kept{"does_not_start", errors.New(m.Version + " was tried before")}
	case m.Arch != runtime.GOARCH:
		return have, &kept{"no_manifest", errors.New("it is for " + m.Arch)}
	case u.hale() < m.Hale:
		return have, &kept{"older_hale", fmt.Errorf("it needs %d", m.Hale)}
	}
	if space, err := u.Free(u.path(Dir)); err != nil {
		return have, err
	} else if space < uint64(m.Size+m.Unpacked+spare) {
		return have, &kept{"no_space", nil}
	}
	u.say(event{State: "start", Version: m.Version, Total: m.Size})
	if err := u.take(ctx, m); err != nil {
		return have, err
	}
	u.tidy(m.Version)
	return m.Version, nil
}

// get reads one of the two small files.
func (u *Updater) get(ctx context.Context, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := u.open(ctx, address)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	raw, err := io.ReadAll(io.LimitReader(body, release.MaxManifest+1))
	switch {
	case err != nil:
		return nil, &kept{"offline", err}
	case len(raw) > release.MaxManifest:
		return nil, &kept{"no_manifest", errors.New("it is too large")}
	}
	return raw, nil
}

func (u *Updater) open(ctx context.Context, address string) (io.ReadCloser, error) {
	if !strings.HasPrefix(address, "https://") {
		return nil, fmt.Errorf("%q is not an https address", address)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "hale-memo-update")
	resp, err := u.Client.Do(req)
	if err != nil {
		return nil, &kept{"offline", err}
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		reason := "no_manifest"
		if resp.StatusCode >= 500 {
			reason = "offline"
		}
		return nil, &kept{reason, errors.New(resp.Status)}
	}
	return resp.Body, nil
}

// take downloads, checks and unpacks m. Its folder appears whole or not at all.
func (u *Updater) take(ctx context.Context, m release.Manifest) error {
	work, err := os.MkdirTemp(u.path(Dir), ".new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	archive, err := os.Create(filepath.Join(work, "archive"))
	if err != nil {
		return err
	}
	defer archive.Close()
	if err := u.download(ctx, m, archive); err != nil {
		return err
	}
	if _, err := archive.Seek(0, io.SeekStart); err != nil {
		return err
	}
	memo := filepath.Join(work, "memo")
	if err := os.Mkdir(memo, 0o755); err != nil {
		return err
	}
	if err := release.Unpack(archive, memo, m.Unpacked); err != nil {
		return &kept{"bad_archive", err}
	}
	if v := release.VersionOf(memo); v != m.Version {
		return &kept{"bad_archive", fmt.Errorf("it holds version %q", v)}
	}
	if err := label(memo, u.path(Image)); err != nil {
		return err
	}
	if u.Try != nil {
		// The person nobody has to get at it.
		if err := os.Chmod(work, 0o755); err != nil {
			return err
		}
		if err := u.Try(ctx, memo); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			st := u.state()
			st.Bad = append(st.Bad, m.Version)
			return errors.Join(&kept{"does_not_start", err}, u.save(st))
		}
		st := u.state()
		st.Good[m.Version] = u.system()
		if err := u.save(st); err != nil {
			return err
		}
	}
	note, err := json.Marshal(m)
	if err != nil {
		return err
	}
	if err := writeWhole(u.path(Dir+"/"+m.Version+".json"), note); err != nil {
		return err
	}
	if err := os.Rename(memo, u.path(Dir+"/"+m.Version)); err != nil {
		return err
	}
	return syncDir(u.path(Dir))
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	return errors.Join(d.Sync(), d.Close())
}

func (u *Updater) download(ctx context.Context, m release.Manifest, to io.Writer) error {
	// Slow is fine, standing still is not.
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	idle := time.AfterFunc(time.Minute, stop)
	defer idle.Stop()
	body, err := u.open(ctx, m.URL)
	if err != nil {
		return err
	}
	defer body.Close()
	sum := sha256.New()
	var done int64
	told := time.Now()
	buf := make([]byte, 256<<10)
	for from := io.LimitReader(body, m.Size+1); ; {
		n, err := from.Read(buf)
		if n > 0 {
			idle.Reset(time.Minute)
			if _, err := io.MultiWriter(to, sum).Write(buf[:n]); err != nil {
				return err
			}
			done += int64(n)
			if time.Since(told) > 250*time.Millisecond || done == m.Size {
				told = time.Now()
				u.say(event{State: "progress", Version: m.Version, Bytes: done, Total: m.Size})
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return &kept{"offline", err}
		}
	}
	if done != m.Size || hex.EncodeToString(sum.Sum(nil)) != strings.ToLower(m.SHA256) {
		return &kept{"bad_archive", errors.New("it is not the one the manifest describes")}
	}
	return nil
}

// tidy keeps the newest version, the one before and the one in use.
func (u *Updater) tidy(newest string) {
	keep := []string{newest}
	raw, _ := os.ReadFile(u.path(inUse))
	keep = append(keep, strings.TrimSpace(string(raw)))
	bad := u.state().Bad
	before := false
	for _, v := range u.versions() {
		if slices.Contains(keep, v) {
			continue
		}
		if !before && !slices.Contains(bad, v) {
			before = true
			continue
		}
		_ = os.RemoveAll(u.path(Dir + "/" + v))
		_ = os.Remove(u.path(Dir + "/" + v + ".json"))
	}
	// What a power cut left. The lock is held, so nobody is working in there.
	left, _ := filepath.Glob(u.path(Dir + "/.new-*"))
	for _, dir := range left {
		_ = os.RemoveAll(dir)
	}
}
