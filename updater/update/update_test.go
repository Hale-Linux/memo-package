package update

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Hale-Linux/memo-package/updater/release"
)

// world is a pretend system and a pretend place where Memo is published.
type world struct {
	t     *testing.T
	u     *Updater
	key   ed25519.PrivateKey
	files map[string][]byte
	srv   *httptest.Server
	out   bytes.Buffer
	tried []string
	fails map[string]bool // versions that do not start
	over  string          // what lies over the image's Memo
}

func newWorld(t *testing.T) *world {
	t.Helper()
	public, private, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, key: private, files: map[string][]byte{}, fails: map[string]bool{}}
	w.srv = httptest.NewTLSServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if body, ok := w.files[r.URL.Path]; ok {
			_, _ = rw.Write(body)
			return
		}
		http.NotFound(rw, r)
	}))
	t.Cleanup(w.srv.Close)
	root := t.TempDir()
	der, _ := x509.MarshalPKIXPublicKey(public)
	w.write(root, KeyFile, string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})))
	w.write(root, "etc/os-release", "ID=hale\nVERSION_ID=45\n")
	w.write(root, Image+"/version", "5.3.0.10\n")
	w.u = New(root, w.srv.URL+"/memo.json", &w.out)
	redirects := w.u.Client.CheckRedirect
	w.u.Client = w.srv.Client()
	w.u.Client.CheckRedirect = redirects
	w.u.Try = func(_ context.Context, dir string) error {
		v := release.VersionOf(dir)
		w.tried = append(w.tried, v)
		if w.fails[v] {
			return errors.New("it crashed")
		}
		return nil
	}
	w.u.Mount = func(from, _ string) error { w.over = filepath.Base(from); return nil }
	return w
}

func (w *world) write(root, name, content string) {
	w.t.Helper()
	path := filepath.Join(root, name)
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o644)); err != nil {
		w.t.Fatal(err)
	}
}

// publish makes a release. change may spoil the manifest before it is signed.
func (w *world) publish(version string, change ...func(*release.Manifest)) {
	w.t.Helper()
	dir := w.t.TempDir()
	w.write(dir, "version", version+"\n")
	w.write(dir, "memo-backend", "program of "+version)
	w.write(dir, "data/a/b.txt", "deep")
	if err := errors.Join(os.Chmod(filepath.Join(dir, "memo-backend"), 0o755), os.Symlink("memo-backend", filepath.Join(dir, "setup"))); err != nil {
		w.t.Fatal(err)
	}
	var archive bytes.Buffer
	size, err := release.Pack(dir, &archive)
	if err != nil {
		w.t.Fatal(err)
	}
	sum := sha256.Sum256(archive.Bytes())
	m := release.Manifest{Version: version, Arch: runtime.GOARCH, URL: w.srv.URL + "/memo.tar.gz", SHA256: hex.EncodeToString(sum[:]),
		Size: int64(archive.Len()), Unpacked: size, Hale: 45}
	for _, c := range change {
		c(&m)
	}
	manifest, signature, err := release.Seal(w.key, m)
	if err != nil {
		w.t.Fatal(err)
	}
	w.files["/memo.tar.gz"], w.files["/memo.json"], w.files["/memo.json.sig"] = archive.Bytes(), manifest, signature
}

// fetch returns the last line that was printed.
func (w *world) fetch() event {
	w.t.Helper()
	w.out.Reset()
	if err := w.u.Fetch(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	var last event
	for line := range bytes.Lines(w.out.Bytes()) {
		last = event{}
		if err := json.Unmarshal(line, &last); err != nil {
			w.t.Fatalf("%s: %v", line, err)
		}
	}
	return last
}

func (w *world) kept(reason string) {
	w.t.Helper()
	got := w.fetch()
	if got.State != "kept" || got.Reason != reason || got.Text["tr"] == "" || got.Text["en"] == "" {
		w.t.Errorf("got %+v, want kept: %s", got, reason)
	}
	left, _ := filepath.Glob(w.u.path(Dir + "/.new-*"))
	if len(left) > 0 {
		w.t.Errorf("left behind: %v", left)
	}
}

// start is the start of the computer.
func (w *world) start() string {
	w.t.Helper()
	w.over = ""
	_ = os.Remove(w.u.path(inUse))
	if err := w.u.Use(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	return w.over
}

func TestFetch_ANewerOneIsUsedFromTheNextStart(t *testing.T) {
	w := newWorld(t)
	w.publish("5.3.0.11")
	if got := w.fetch(); got.State != "done" || got.Version != "5.3.0.11" {
		t.Fatalf("got %+v", got)
	}
	if !strings.Contains(w.out.String(), `"state":"progress"`) {
		t.Errorf("no progress: %s", w.out.String())
	}
	dir := w.u.path(Dir + "/5.3.0.11")
	if info, err := os.Stat(filepath.Join(dir, "memo-backend")); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("program: %v %v", info, err)
	}
	if to, err := os.Readlink(filepath.Join(dir, "setup")); err != nil || to != "memo-backend" {
		t.Errorf("link: %q %v", to, err)
	}
	w.kept("newest")
	if got := w.start(); got != "5.3.0.11" {
		t.Errorf("used %q", got)
	}
}

func TestFetch_KeepsTheOneBefore(t *testing.T) {
	w := newWorld(t)
	for _, v := range []string{"5.3.0.11", "5.3.0.12", "5.4.0.1"} {
		w.publish(v)
		if got := w.fetch(); got.State != "done" {
			t.Fatalf("%s: %+v", v, got)
		}
	}
	if got := w.u.versions(); !slices.Equal(got, []string{"5.4.0.1", "5.3.0.12"}) {
		t.Errorf("kept %v", got)
	}
	// It worked when it was fetched and does not any more, after an update of the system.
	w.tried = nil
	if got := w.start(); got != "5.4.0.1" || len(w.tried) > 0 {
		t.Errorf("used %q, tried %v again on the same system", got, w.tried)
	}
	w.write(w.u.Root, "proc/cmdline", "quiet ostree=/ostree/boot.1/hale/2/0\n")
	w.fails["5.4.0.1"] = true
	if got := w.start(); got != "5.3.0.12" {
		t.Errorf("used %q", got)
	}
	w.write(w.u.Root, "proc/cmdline", "quiet ostree=/ostree/boot.1/hale/3/0\n")
	w.fails["5.3.0.12"] = true
	if got := w.start(); got != "" {
		t.Errorf("used %q instead of the one of the image", got)
	}
	w.kept("does_not_start")
}

func TestFetch_ReasonsToKeep(t *testing.T) {
	t.Run("no key", func(t *testing.T) {
		w := newWorld(t)
		w.publish("5.3.0.11")
		_ = os.Remove(w.u.path(KeyFile))
		w.kept("no_key")
		if _, err := os.Stat(w.u.path(Dir)); !os.IsNotExist(err) {
			t.Error("something was made without a key")
		}
	})
	t.Run("no source", func(t *testing.T) { w := newWorld(t); w.u.Source = ""; w.kept("no_source") })
	t.Run("nothing there", func(t *testing.T) { newWorld(t).kept("no_manifest") })
	t.Run("offline", func(t *testing.T) { w := newWorld(t); w.srv.Close(); w.kept("offline") })
	t.Run("older", func(t *testing.T) { w := newWorld(t); w.publish("5.3.0.9"); w.kept("newest") })
	t.Run("other processor", func(t *testing.T) {
		w := newWorld(t)
		w.publish("5.3.0.11", func(m *release.Manifest) { m.Arch = "riscv64" })
		w.kept("no_manifest")
	})
	t.Run("newer system", func(t *testing.T) {
		w := newWorld(t)
		w.publish("5.3.0.11", func(m *release.Manifest) { m.Hale = 46 })
		w.kept("older_hale")
	})
	t.Run("disk full", func(t *testing.T) {
		w := newWorld(t)
		w.publish("5.3.0.11")
		w.u.Free = func(string) (uint64, error) { return 1 << 20, nil }
		w.kept("no_space")
	})
	t.Run("does not start", func(t *testing.T) {
		w := newWorld(t)
		w.fails["5.3.0.11"] = true
		w.publish("5.3.0.11")
		w.kept("does_not_start")
		w.kept("does_not_start")
		if len(w.tried) != 1 || len(w.u.versions()) != 0 {
			t.Errorf("tried %v, there %v", w.tried, w.u.versions())
		}
	})
}

func TestFetch_NothingUnsignedOrChanged(t *testing.T) {
	spoil := map[string]func(*world){
		"changed manifest": func(w *world) {
			w.files["/memo.json"] = bytes.Replace(w.files["/memo.json"], []byte("5.3.0.11"), []byte("5.3.0.99"), 1)
		},
		"no signature": func(w *world) { w.files["/memo.json.sig"] = []byte("\n") },
		"another key": func(w *world) {
			_, w.key, _ = ed25519.GenerateKey(nil)
			w.publish("5.3.0.11")
		},
	}
	for name, change := range spoil {
		t.Run(name, func(t *testing.T) { w := newWorld(t); w.publish("5.3.0.11"); change(w); w.kept("bad_signature") })
	}
	for name, change := range map[string]func(*world){
		"changed archive": func(w *world) { w.files["/memo.tar.gz"][40] ^= 1 },
		"cut archive":     func(w *world) { w.files["/memo.tar.gz"] = w.files["/memo.tar.gz"][:60] },
		"longer archive":  func(w *world) { w.files["/memo.tar.gz"] = append(w.files["/memo.tar.gz"], 0) },
		"other version": func(w *world) {
			w.publish("5.3.0.11", func(m *release.Manifest) { m.Version = "5.3.0.12" })
		},
		"larger than it says": func(w *world) {
			w.publish("5.3.0.11", func(m *release.Manifest) { m.Unpacked = 5 })
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.publish("5.3.0.11")
			change(w)
			w.kept("bad_archive")
			if len(w.tried) > 0 || len(w.u.versions()) > 0 {
				t.Errorf("tried %v, there %v", w.tried, w.u.versions())
			}
		})
	}
}

func TestFetch_ASystemThatDoesNotRunYet(t *testing.T) {
	w := newWorld(t)
	w.u.Try = nil // --root
	w.publish("5.3.0.11")
	if got := w.fetch(); got.State != "done" {
		t.Fatalf("got %+v", got)
	}
	w.fails["5.3.0.11"] = true
	w.u.Try = func(context.Context, string) error { return errors.New("it crashed") }
	if got := w.start(); got != "" {
		t.Errorf("used %q, which was never tried and does not start", got)
	}
}

func TestUse_TheImageCatchesUpAndTheSystemGoesBack(t *testing.T) {
	w := newWorld(t)
	w.publish("5.3.0.11")
	w.fetch()
	w.write(w.u.Root, "etc/os-release", "VERSION_ID=44\n")
	if got := w.start(); got != "" {
		t.Errorf("used %q, which needs a newer Hale", got)
	}
	w.write(w.u.Root, "etc/os-release", "VERSION_ID=45\n")
	w.write(w.u.Root, Image+"/version", "5.3.0.12\n")
	if got := w.start(); got != "" {
		t.Errorf("used %q, which is older than the one of the image", got)
	}
}

func TestTry_WaitsForTheAnswer(t *testing.T) {
	if _, err := os.Stat("/usr/bin/python3"); err != nil {
		t.Skip("needs python3")
	}
	for name, c := range map[string]struct {
		program string
		works   bool
	}{
		"answers": {"#!/usr/bin/python3 -I\nimport os, socket, time\ns = socket.socket(socket.AF_UNIX, socket.SOCK_DGRAM)\ns.sendto(b'READY=1', os.environ['NOTIFY_SOCKET'])\ntime.sleep(60)\n", true},
		"crashes": {"#!/bin/sh\necho no such library >&2\nexit 127\n", false},
	} {
		dir := t.TempDir()
		for d := dir; d != os.TempDir() && d != "/"; d = filepath.Dir(d) {
			_ = os.Chmod(d, 0o755)
		}
		if err := os.WriteFile(filepath.Join(dir, "memo-backend"), []byte(c.program), 0o755); err != nil {
			t.Fatal(err)
		}
		err := try(context.Background(), dir)
		if (err == nil) != c.works || !c.works && !strings.Contains(err.Error(), "no such library") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// The Memo that `make build` left, when there is one.
func TestTry_TheRealMemo(t *testing.T) {
	root, err := filepath.Abs("../../build/root/usr/lib/memo")
	if err != nil {
		t.Fatal(err)
	}
	if release.VersionOf(root) == "" {
		t.Skip("Memo is not built")
	}
	if err := try(context.Background(), root); err != nil {
		t.Error(err)
	}
}
