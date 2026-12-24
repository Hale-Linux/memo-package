// Package update keeps a newer Memo than the one of the image in /var/lib/hale/memo and
// puts it in the place of that one when the computer starts.
package update

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Places below the root of the system.
const (
	Dir     = "var/lib/hale/memo"
	Image   = "usr/lib/memo"
	KeyFile = "usr/share/pki/hale/memo.pub"
	inUse   = "run/hale/memo-version" // the version that lies over the one of the image
)

// Updater works on the system below Root.
type Updater struct {
	Root   string
	Source string // address of the manifest
	Client *http.Client
	Out    io.Writer
	// Try starts the Memo in a folder as nobody and reports whether it works. It is
	// nil where that is impossible: in a system that is not running yet.
	Try   func(ctx context.Context, dir string) error
	Mount func(from, to string) error
	Free  func(dir string) (uint64, error)
}

// New works on the system below root.
func New(root, source string, out io.Writer) *Updater {
	u := &Updater{Root: root, Source: strings.ReplaceAll(source, "{arch}", runtime.GOARCH), Out: out, Mount: bind, Free: free}
	u.Client = &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) > 5 {
			return errors.New("it leads away from https")
		}
		return nil
	}}
	if filepath.Clean(root) == "/" {
		u.Try = try
	}
	return u
}

func (u *Updater) path(name string) string { return filepath.Join(u.Root, name) }

// state is what is known about the versions, in state.json.
type state struct {
	Good map[string]string `json:"good"` // version: the system it started on
	Bad  []string          `json:"bad"`  // did not start, never to be tried again
}

func (u *Updater) state() (s state) {
	raw, err := os.ReadFile(u.path(Dir + "/state.json"))
	if err == nil {
		_ = json.Unmarshal(raw, &s) // damaged: everything is tried again
	}
	if s.Good == nil {
		s.Good = map[string]string{}
	}
	return s
}

// system tells the installed systems apart. What started on one is not tried again at
// every start of the computer, only after an update of the system.
func (u *Updater) system() string {
	sum := sha256.New()
	for _, name := range []string{"etc/os-release", "proc/cmdline"} {
		raw, _ := os.ReadFile(u.path(name))
		if name == "proc/cmdline" { // only the part that names the deployment
			fields := slices.DeleteFunc(strings.Fields(string(raw)), func(f string) bool { return !strings.HasPrefix(f, "ostree=") })
			raw = []byte(strings.Join(fields, " "))
		}
		_, _ = sum.Write(append(raw, 0))
	}
	return hex.EncodeToString(sum.Sum(nil)[:8])
}

func (u *Updater) save(s state) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	return writeWhole(u.path(Dir+"/state.json"), raw)
}

// writeWhole replaces a file at once: after a power cut it is the old or the new one.
func writeWhole(path string, content []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".write-")
	if err != nil {
		return err
	}
	_, err = f.Write(content)
	err = errors.Join(err, f.Chmod(0o644), f.Sync(), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), path)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// hale is the version of the system, 0 when it does not say.
func (u *Updater) hale() int {
	for _, name := range []string{"etc/os-release", "usr/lib/os-release"} {
		raw, err := os.ReadFile(u.path(name))
		if err != nil {
			continue
		}
		for line := range strings.Lines(string(raw)) {
			if v, ok := strings.CutPrefix(strings.TrimSpace(line), "VERSION_ID="); ok {
				v, _, _ = strings.Cut(strings.Trim(v, `"'`), ".")
				n, _ := strconv.Atoi(v)
				return n
			}
		}
	}
	return 0
}

// lock keeps a second updater out until the returned function is called.
func (u *Updater) lock() (func(), error) {
	if err := os.MkdirAll(u.path(Dir), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(u.path(Dir+"/.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return nil, errors.New("another update is going on")
	}
	return func() { _ = f.Close() }, nil
}

func free(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return st.Bavail * uint64(st.Bsize), nil
}

// event is one line of the output.
type event struct {
	State   string            `json:"state"`
	Version string            `json:"version,omitempty"`
	Bytes   int64             `json:"bytes,omitempty"`
	Total   int64             `json:"total,omitempty"`
	Reason  string            `json:"reason,omitempty"`
	Text    map[string]string `json:"text,omitempty"`
}

func (u *Updater) say(e event) {
	if u.Out == nil {
		return
	}
	enc := json.NewEncoder(u.Out)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(e)
}

// kept is the reason why the Memo that is there stays. It is no failure.
type kept struct {
	reason string
	err    error
}

func (k *kept) Error() string { return k.reason + ": " + cmp.Or(errText(k.err), "-") }

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

var texts = map[string][2]string{
	"no_key":         {"Yeni Memo sürümleri için imza anahtarı bu sistemde yok. Sistemle gelen Memo kullanılıyor.", "This system has no key for newer versions of Memo. The one that came with it is used."},
	"no_source":      {"Yeni Memo sürümlerinin adresi bu sistemde yok. Sistemle gelen Memo kullanılıyor.", "This system does not know where newer versions of Memo are. The one that came with it is used."},
	"offline":        {"Yeni bir Memo aranamadı, internet yok. Daha sonra yeniden bakılacak.", "There was no internet to look for a newer Memo. It is looked for again later."},
	"no_manifest":    {"Yeni bir Memo sürümü yayımlanmamış.", "No newer version of Memo has been published."},
	"newest":         {"Memo zaten en yeni sürümde.", "Memo is the newest version already."},
	"older_hale":     {"Yeni Memo, Hale'nin daha yeni bir sürümünü istiyor.", "The newer Memo needs a newer version of Hale."},
	"bad_signature":  {"İndirilen Memo'nun imzası doğru değil; kullanılmadı.", "The signature of the downloaded Memo is not good, so it was not used."},
	"bad_archive":    {"İndirilen Memo bozuk; kullanılmadı.", "The downloaded Memo is damaged, so it was not used."},
	"no_space":       {"Yeni Memo için diskte yer yok.", "There is no space on the disk for the newer Memo."},
	"does_not_start": {"Yeni Memo bu bilgisayarda başlamadı; önceki sürüm kullanılıyor.", "The newer Memo did not start on this computer, so the version before is used."},
}

// versions lists the unpacked ones, the newest first.
func (u *Updater) versions() []string {
	entries, _ := os.ReadDir(u.path(Dir))
	var out []string
	for _, e := range entries {
		if e.IsDir() && validFolder(e.Name()) {
			out = append(out, e.Name())
		}
	}
	slices.SortFunc(out, func(a, b string) int { return compare(b, a) })
	return out
}
