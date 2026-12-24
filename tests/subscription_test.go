package tests

import (
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type subscriptions struct {
	Bundled     bool
	ProblemCode string `json:"problem_code"`
	Providers   []string
	Accounts    []any
	Login       struct {
		Running bool
		URL     string
		Error   string
	}
}

// The program for subscriptions lies where nobody can write, its data in the person's own
// folder, and the address of the sign-in page comes up. Nobody signs in here.
func TestSubscriptionPage(t *testing.T) {
	p := login(t)
	a, code := p.setup(t, `{"mode":"subscription","service":"codex"}`)
	if code != 0 || a["pending"] != "sign_in" || a["configured"] != true {
		t.Fatalf("subscription: %v, exit %d", a, code)
	}
	program := filepath.Join(p.root, "usr/lib/memo/binaries")
	before := files(t, program)
	m := p.start(t)
	m.call("POST", "/api/subscriptions", map[string]string{"action": "login", "provider": "codex"}, nil)
	var s subscriptions
	eventually(t, "the address of the page", 40*time.Second, func() bool {
		s = subscriptions{}
		m.call("GET", "/api/subscriptions", nil, &s)
		return s.Login.URL != ""
	})
	if u, err := url.Parse(s.Login.URL); err != nil || u.Scheme != "https" || u.Host != "auth.openai.com" {
		t.Errorf("the page is at %q", s.Login.URL)
	}
	if !s.Bundled || s.ProblemCode != "" || len(s.Accounts) > 0 {
		t.Errorf("subscriptions: %+v", s)
	}
	eventually(t, "the page to be opened", 10*time.Second, func() bool {
		raw, _ := os.ReadFile(filepath.Join(p.home, "opened"))
		return strings.Contains(string(raw), "xdg-open https://auth.openai.com/")
	})
	// A name can have an address where nothing can be reached, so the connection decides.
	if way, err := net.DialTimeout("tcp", "auth.openai.com:443", 5*time.Second); err != nil {
		t.Logf("not fetched, no internet: %v", err)
	} else if resp, err := (&http.Client{Timeout: 20 * time.Second}).Get(s.Login.URL); err != nil {
		_ = way.Close()
		t.Error(err)
	} else {
		_ = way.Close()
		page, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		t.Logf("the page answers %s with %d bytes", resp.Status, len(page))
	}
	m.call("POST", "/api/subscriptions", map[string]string{"action": "cancel_login"}, nil)
	if _, err := os.Stat(filepath.Join(p.home, ".memo")); err != nil {
		t.Error(err)
	}
	after := files(t, program)
	if len(after) != len(before) {
		t.Errorf("%d files became %d", len(before), len(after))
	}
	for path, content := range before {
		if after[path] != content {
			t.Errorf("%s has changed", path)
		}
	}
}

// What the installation medium holds refuses what it cannot do and leaves nothing.
func TestSignInOnTheMedium(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command("make", "-s", "install-medium", "DESTDIR="+root, "PREFIX=/usr")
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	setup := filepath.Join(root, "usr/lib/memo/setup")
	state := filepath.Join(t.TempDir(), "sign-in")
	for _, args := range [][]string{{}, {"status"}, {"login"}, {"login", "--service", "codex", "--state", "here"},
		{"login", "--service", "codex", "--state", state, "more"},
		// Its maker allows that in its own program only.
		{"login", "--service", "claude", "--state", state}} {
		cmd := exec.Command(setup, args...)
		if err := cmd.Run(); err == nil || cmd.ProcessState.ExitCode() != 2 {
			t.Errorf("setup %v: %v", args, err)
		}
	}
	if left, _ := filepath.Glob(state + "/*"); len(left) > 0 {
		t.Errorf("left: %v", left)
	}
}
