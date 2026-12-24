package tests

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Both programs that fetch the engine say what went wrong and leave a folder that the
// next call can use. Nothing answers at the address, so nothing is downloaded here.
func TestEngineWithoutInternet(t *testing.T) {
	medium := t.TempDir()
	cmd := exec.Command("make", "-s", "install-medium", "DESTDIR="+medium, "PREFIX=/usr")
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	p := login(t)
	for _, root := range []string{medium, p.root} {
		setup := filepath.Join(root, "usr/lib/memo/setup")
		data := filepath.Join(t.TempDir(), "var/lib/memo")
		run := func(args ...string) ([]byte, int) {
			cmd := exec.Command(setup, append([]string{"engine"}, args...)...)
			cmd.Env = append(os.Environ(), "MEMO_UPDATE_BEACON_URL=http://127.0.0.1:1/version.json")
			out, _ := cmd.Output()
			return out, cmd.ProcessState.ExitCode()
		}
		out, code := run("--data", data)
		var said struct {
			Event, Code string
			Text        map[string]string
		}
		if err := json.Unmarshal(out, &said); err != nil || code != 1 || said.Event != "failed" || said.Code != "offline" || said.Text["tr"] == "" || said.Text["en"] == "" {
			t.Errorf("%s: %s, exit %d, %v", setup, out, code, err)
		}
		for _, args := range [][]string{nil, {"--data", "here"}, {"--data", data, "more"}} {
			if out, code := run(args...); code != 2 || len(out) > 0 {
				t.Errorf("%v: %s, exit %d", args, out, code)
			}
		}
	}
}
