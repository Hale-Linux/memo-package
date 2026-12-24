package update

import (
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Hale-Linux/memo-package/updater/release"
)

// The way of a real release: a key made with openssl, `memo-release`, a server, and the
// installed program on a system that is being installed.
func TestReleaseToAnInstalledSystem(t *testing.T) {
	if _, err := exec.LookPath("openssl"); err != nil {
		t.Skip("needs openssl")
	}
	run := func(env []string, name string, args ...string) string {
		t.Helper()
		cmd := exec.Command(name, args...)
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v: %s", name, args, err, out)
		}
		return string(out)
	}
	dir := t.TempDir()
	at := func(name string) string { return filepath.Join(dir, name) }
	run(nil, "openssl", "genpkey", "-algorithm", "ed25519", "-out", at("memo.key"))
	root, memo := at("root"), at("new")
	for path, content := range map[string]string{filepath.Join(root, "etc/os-release"): "VERSION_ID=45\n",
		filepath.Join(root, Image, "version"): "5.3.0.10\n", filepath.Join(root, KeyFile): "",
		filepath.Join(memo, "version"): "5.3.0.11\n", filepath.Join(memo, "memo-backend"): "program", at("out/x"): ""} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	run(nil, "openssl", "pkey", "-in", at("memo.key"), "-pubout", "-out", filepath.Join(root, KeyFile))
	srv := httptest.NewTLSServer(http.FileServer(http.Dir(at("out"))))
	t.Cleanup(srv.Close)
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(at("ca.pem"), ca, 0o644); err != nil {
		t.Fatal(err)
	}
	arch := strings.TrimSpace(run(nil, "go", "env", "GOARCH"))
	run(nil, "go", "run", "../cmd/memo-release", "-memo", memo, "-key", at("memo.key"), "-url", srv.URL, "-out", at("out"), "-arch", arch, "-hale", "45")
	run(nil, "go", "build", "-o", at("hale-memo-update"), "../cmd/hale-memo-update")
	args := []string{"--root", root, "--source", srv.URL + "/memo-{arch}.json"}
	said := run([]string{"SSL_CERT_FILE=" + at("ca.pem")}, at("hale-memo-update"), args...)
	if !strings.Contains(said, `"state":"done","version":"5.3.0.11"`) {
		t.Errorf("it said %s", said)
	}
	if v := release.VersionOf(filepath.Join(root, Dir, "5.3.0.11")); v != "5.3.0.11" {
		t.Errorf("version %q is there", v)
	}
	if said := run(nil, at("hale-memo-update"), args...); !strings.Contains(said, `"reason":"offline"`) {
		t.Errorf("with an unknown certificate it said %s", said)
	}
}
