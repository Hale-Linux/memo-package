package tests

import (
	"bufio"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// answerTo sends a request that shows key ("" for none) and returns the status.
func (m *memo) answerTo(method, path, key string) int {
	m.Helper()
	req, err := http.NewRequestWithContext(m.Context(), method, m.url+path, nil)
	if err != nil {
		m.Fatal(err)
	}
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		m.Fatal(err)
	}
	_ = resp.Body.Close()
	return resp.StatusCode
}

// Every program that shares the network reaches Memo's address, an app in a sandbox too.
// Only the key opens it, and only the person can read the key.
func TestKey(t *testing.T) {
	p := login(t)
	m := p.start(t)
	file := filepath.Join(p.runtime, "memo/token")
	key := p.key()
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(key) {
		t.Fatalf("the key is not 64 hexadecimal digits: %d characters", len(key))
	}
	for path, want := range map[string]os.FileMode{file: 0o600, filepath.Dir(file): 0o700} {
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %v", path, info.Mode(), err, want)
		}
	}
	token, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if address, err := os.Stat(m.address()); err != nil || address.ModTime().Before(token.ModTime()) {
		t.Errorf("the address was there before the key: %v", err)
	}

	paths := []string{"/", "/index.html", "/api/status", "/api/chats", "/api/setup/status", "/api/agent/enabled",
		"/api/mascot/activity?stream=1", "/api/events", "/api/v1/status", "/v1/models", "/mcp", "/nowhere"}
	refused := func(what, key string) {
		t.Helper()
		for _, path := range paths {
			for _, method := range []string{"GET", "POST", "OPTIONS"} {
				if got := m.answerTo(method, path, key); got != http.StatusUnauthorized {
					t.Errorf("%s: %s %s is answered with %d", what, method, path, got)
				}
			}
		}
	}
	refused("without the key", "")
	refused("half of the key", key[:32])
	refused("a key that somebody made up", strings.Repeat("0", 64))
	if got := m.answerTo("GET", "/api/status", key); got != http.StatusOK {
		t.Errorf("with the key: %d", got)
	}

	// A second Memo that somebody starts by hand ends, and the key stays what it was.
	if out, err := p.command(t).CombinedOutput(); err == nil {
		t.Errorf("a second Memo runs: %s", out)
	}
	if p.key() != key {
		t.Fatal("a second Memo changed the key")
	}

	m.stop()
	m = p.start(t)
	if now := p.key(); now == key || len(now) != 64 {
		t.Error("the key is the one of the last start")
	}
	refused("the key of the last start", key)
	if strings.Contains(m.log.String(), p.key()) {
		t.Error("the journal holds the key")
	}
}

// What belongs to Memo shows the key by itself: the terminal, the setup, and the server
// through which another assistant uses Memo. That one brings a token of its own.
func TestKeyOfMemosOwnPrograms(t *testing.T) {
	p := login(t)
	p.start(t)
	terminal := func(args ...string) *exec.Cmd {
		return p.as(exec.Command(filepath.Join(p.root, "usr/bin/memo"), args...))
	}
	for _, args := range [][]string{{"status"}, {"mcp", "enable"}, {"mcp", "status"}} {
		if out, err := terminal(args...).CombinedOutput(); err != nil {
			t.Errorf("memo %v: %v %s", args, err, out)
		}
	}
	if a, code := p.setup(t, `{"mode":"free"}`); code != 1 || a["problem"].(map[string]any)["code"] != "running" {
		t.Errorf("the setup beside a running Memo: %v, exit %d", a, code)
	}

	made, err := terminal("mcp", "client", "create", "test").CombinedOutput()
	token := regexp.MustCompile(`memo-mcp-[0-9A-Za-z_-]+`).FindString(string(made))
	if err != nil || token == "" {
		t.Fatalf("memo mcp client create: %v %s", err, made)
	}
	mcp := terminal("mcp", "--no-start", "--token", token)
	in, _ := mcp.StdinPipe()
	out, _ := mcp.StdoutPipe()
	if err := mcp.Start(); err != nil {
		t.Fatal(err)
	}
	late := time.AfterFunc(20*time.Second, func() { _ = mcp.Process.Kill() })
	defer late.Stop()
	_, _ = in.Write([]byte(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
`))
	answered := false
	for lines := bufio.NewScanner(out); !answered && lines.Scan(); {
		answered = strings.Contains(lines.Text(), `"tools":[`)
	}
	_ = in.Close()
	_ = mcp.Wait()
	if !answered {
		t.Error("memo mcp does not get the tools of Memo")
	}
}

// An app in a sandbox has the network of the computer but not the folder of the session:
// it finds Memo and gets nothing.
func TestKeyFromASandbox(t *testing.T) {
	p := login(t)
	m := p.start(t)
	session := filepath.Join(p.runtime, "memo")
	script := `cat "$1/token" "$1/address" 2>/dev/null; curl -s -o /dev/null -w "%{http_code}" "$2/api/chats"`
	inside := []string{"/bin/sh", "-c", script, "app", session, m.url}
	ways := [][]string{
		{"bwrap", "--dev-bind", "/", "/", "--tmpfs", session},
		{"proot", "-b", t.TempDir() + ":" + session},
	}
	for _, way := range ways {
		if exec.Command(way[0], append(way[1:], "true")...).Run() != nil {
			continue // not here, or not allowed here
		}
		out, err := p.as(exec.Command(way[0], append(way[1:], inside...)...)).CombinedOutput()
		if err != nil || string(out) != "401" {
			t.Errorf("an app in a sandbox (%s) gets %q, %v", way[0], out, err)
		}
		return
	}
	t.Skip("no sandbox can be made here")
}
