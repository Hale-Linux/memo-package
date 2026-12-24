package tests

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func empty(t *testing.T, dir string) {
	t.Helper()
	list, err := os.ReadDir(dir)
	if err != nil || len(list) > 0 {
		t.Errorf("%s: %v %v", dir, list, err)
	}
}

func TestSetupDecidesLater(t *testing.T) {
	p := login(t)
	if a, code := p.setup(t, "", "status"); code != 0 || a["configured"] != false {
		t.Errorf("status before the first start: %v, exit %d", a, code)
	}
	if a, code := p.setup(t, `{"mode":"later","provider":"","api_key":"","model":""}`); code != 0 || a["ok"] != true {
		t.Errorf("later: %v, exit %d", a, code)
	}
	empty(t, p.home)
}

func TestSetupRefuses(t *testing.T) {
	p := login(t)
	for input, want := range map[string]int{
		``:                                  2,
		`{"mode":`:                          2,
		`{"mode":7}`:                        2,
		strings.Repeat(" ", 140_000) + `{}`: 2,
		`{}`:                                1,
		`{"mode":"gratis"}`:                 1,
		`{"mode":"key","api_key":""}`:       1,
		`{"mode":"key","api_key":"SECRET"}`: 1, // whose key?
	} {
		if a, code := p.setup(t, input); code != want || code == 1 && a["problem"] == nil {
			t.Errorf("%.40q: %v, exit %d, want %d", input, a, code, want)
		}
	}
	if _, code := p.setup(t, "{}", "--help"); code != 2 {
		t.Errorf("unknown argument: exit %d", code)
	}
	empty(t, p.home)
}

// An installation medium can be years old. A name that is gone since then does not cost the rest of the choice.
func TestSetupFromAnOldMedium(t *testing.T) {
	for input, mode := range map[string]string{
		`{"mode":"free","agents":["gone"]}`:                   "free",
		`{"mode":"local","model":"../gone"}`:                  "local",
		`{"mode":"subscription","service":"gone"}`:            "later",
		`{"mode":"subscription","service":"gone","agents":7}`: "",
	} {
		p := login(t)
		a, code := p.setup(t, input)
		if problem, _ := a["problem"].(map[string]any); problem["code"] == "too_small" {
			continue // no model runs on this computer
		}
		if mode == "" && code != 2 || mode != "" && (code != 0 || a["ok"] != true || a["mode"] != mode) {
			t.Errorf("%s: %v, exit %d, want %q", input, a, code, mode)
		}
	}
}

// After the setup Memo starts ready to answer and the window has nothing to ask.
func TestSetupFree(t *testing.T) {
	p := login(t)
	a, code := p.setup(t, `{"mode":"free"}`)
	if code != 0 || a["configured"] != true || a["provider"] != "kilo" {
		t.Fatalf("free: %v, exit %d", a, code)
	}
	if a, _ := p.setup(t, "", "status"); a["mode"] != "free" || a["configured"] != true {
		t.Errorf("status: %v", a)
	}
	m := p.start(t)
	var onboarding map[string]any
	m.call("GET", "/api/onboarding", nil, &onboarding)
	if onboarding["completed"] != true {
		t.Errorf("onboarding: %v", onboarding)
	}
	var active map[string]string
	m.call("GET", "/api/providers/active", nil, &active)
	if active["provider"] != "Kilo" {
		t.Errorf("active provider: %v", active)
	}
	// Now the running Memo owns its settings.
	if a, code := p.setup(t, `{"mode":"free"}`); code != 1 || a["problem"].(map[string]any)["code"] != "running" {
		t.Errorf("setup beside a running Memo: %v, exit %d", a, code)
	}
	// The first settings of Hale have arrived.
	raw, err := os.ReadFile(filepath.Join(p.home, ".memo/config/config.yaml"))
	if err != nil || !strings.Contains(string(raw), "embedding_auto_start: false") {
		t.Errorf("first settings: %v", err)
	}
}

// Without internet the key is kept, unreadable for others, and the answer says that it was
// not tried.
func TestSetupKeyWithoutInternet(t *testing.T) {
	if _, err := net.LookupHost("api.openai.com"); err == nil {
		t.Skip("this computer is online, the key would be tried")
	}
	p := login(t)
	a, code := p.setup(t, `{"mode":"key","provider":"openai","api_key":"sk-SECRET-0123456789","model":""}`)
	problem, _ := a["problem"].(map[string]any)
	if code != 0 || a["ok"] != true || a["key_checked"] != false || a["model"] == "" || problem["code"] != "network" {
		t.Fatalf("key: %v, exit %d", a, code)
	}
	err := filepath.WalkDir(p.home, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(path)
		if strings.Contains(string(raw), "SECRET") {
			t.Errorf("the key can be read in %s", path)
		}
		if info, _ := d.Info(); info.Mode().Perm()&0o077 != 0 && !strings.HasSuffix(path, "config.yaml") {
			t.Errorf("%s is open to others: %s", path, info.Mode())
		}
		return err
	})
	if err != nil {
		t.Error(err)
	}
	m := p.start(t)
	var providers []map[string]any
	m.call("GET", "/api/providers", nil, &providers)
	if raw, _ := json.Marshal(providers); !strings.Contains(string(raw), "sk-SECRET-0123456789") {
		t.Error("Memo does not get the key back")
	}
	m.call("GET", "/api/status", nil, nil)
}
