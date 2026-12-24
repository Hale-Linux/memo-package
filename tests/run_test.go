package tests

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// The tree Memo is installed in: MEMO_ROOT, or what `make build` leaves in build/root.
func tree(t testing.TB) string {
	t.Helper()
	root := os.Getenv("MEMO_ROOT")
	if root == "" {
		root = "../build/root"
	}
	root, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "usr/lib/memo/memo-backend")); err != nil {
		t.Fatalf("Memo is not there, run `make build` first: %v", err)
	}
	return root
}

// person is somebody who is logged in: a home, a runtime directory and the environment of
// their services.
type person struct {
	uid                 int
	root, home, runtime string
	env                 []string
}

func login(t testing.TB) *person {
	t.Helper()
	return loginAs(t, os.Getuid())
}

// loginAs is for tests with several people. Only root can be somebody else.
func loginAs(t testing.TB, uid int) *person {
	t.Helper()
	dir := t.TempDir()
	p := &person{uid: uid, root: tree(t), home: filepath.Join(dir, "home"), runtime: filepath.Join(dir, "run")}
	for _, d := range []string{p.home, p.runtime} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(d, uid, -1); err != nil {
			t.Fatal(err)
		}
	}
	for d := dir; d != os.TempDir() && d != "/"; d = filepath.Dir(d) {
		if err := os.Chmod(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	bin := noDesktop(t, dir)
	p.env = []string{"HOME=" + p.home, "USER=ayse", "LOGNAME=ayse", "LANG=tr_TR.UTF-8", "XDG_RUNTIME_DIR=" + p.runtime,
		"PATH=" + bin + ":" + filepath.Join(p.root, "usr/bin") + ":/usr/bin:/bin", "BROWSER=" + filepath.Join(bin, "xdg-open"),
		"DBUS_SESSION_BUS_ADDRESS=unix:path=" + filepath.Join(p.runtime, "no-bus")}
	return p
}

// noDesktop makes stand-ins for what opens a page. They write down what they were asked
// for: no test may open anything in the browser of the person who runs it.
func noDesktop(t testing.TB, dir string) (bin string) {
	t.Helper()
	bin = filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\necho \"${0##*/} $*\" >> ~/opened\n"
	for _, name := range []string{"xdg-open", "gio", "kde-open", "systemd-run", "firefox", "flatpak"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return bin
}

// No test starts Memo with a way to the real desktop.
func TestNoDesktopWithinReach(t *testing.T) {
	p := login(t)
	out, err := p.as(exec.Command("/bin/sh", "-c",
		`for p in xdg-open gio kde-open systemd-run firefox flatpak; do command -v $p; done; echo "$BROWSER"; echo "[$DISPLAY$WAYLAND_DISPLAY]"`)).Output()
	lines := strings.Fields(string(out))
	if err != nil || len(lines) != 8 || lines[7] != "[]" {
		t.Fatalf("%q, %v", lines, err)
	}
	for _, path := range lines[:7] {
		if !strings.HasPrefix(path, filepath.Dir(p.home)) {
			t.Errorf("the real %s is within reach", path)
		}
	}
}

// unit reads the settings of a [Section] of a unit file, without line continuations.
func unit(t testing.TB, root, name string) map[string][]string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(root, "usr/lib/systemd/user", name))
	if err != nil {
		t.Fatal(err)
	}
	settings := map[string][]string{}
	section := ""
	for line := range strings.Lines(string(raw)) {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || line[0] == '#':
		case line[0] == '[':
			section = strings.Trim(line, "[]")
		default:
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				t.Fatalf("%s: %q", name, line)
			}
			settings[section+"."+key] = append(settings[section+"."+key], value)
		}
	}
	return settings
}

// setup runs /usr/lib/memo/setup.
func (p *person) setup(t testing.TB, input string, args ...string) (answer map[string]any, code int) {
	t.Helper()
	cmd := exec.Command(filepath.Join(p.root, "usr/lib/memo/setup"), args...)
	cmd.Env, cmd.Stdin = p.env, strings.NewReader(input)
	var errOut bytes.Buffer
	cmd.Stderr = &errOut
	out, err := cmd.Output()
	if err != nil && cmd.ProcessState == nil {
		t.Fatal(err)
	}
	if len(out) > 0 {
		if err := json.Unmarshal(out, &answer); err != nil {
			t.Fatalf("setup %v printed %q: %v", args, out, err)
		}
	}
	if strings.Contains(string(out)+errOut.String(), "SECRET") {
		t.Errorf("setup %v repeats the key: %s%s", args, out, &errOut)
	}
	return answer, cmd.ProcessState.ExitCode()
}

// memo is a Memo that runs the way memo.service starts it.
type memo struct {
	*testing.T
	person *person
	cmd    *exec.Cmd
	url    string
	ready  time.Duration
	log    *output
	ended  chan struct{}
}

type output struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (o *output) Write(p []byte) (int, error) {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.Write(p)
}

func (o *output) String() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.b.String()
}

// as makes cmd a program of this person.
func (p *person) as(cmd *exec.Cmd) *exec.Cmd {
	cmd.Dir, cmd.Env = p.home, p.env
	if p.uid != os.Getuid() {
		cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(p.uid), Gid: uint32(p.uid)}}
	}
	return cmd
}

// command is what the unit starts, with the environment it sets.
func (p *person) command(t testing.TB) *exec.Cmd {
	t.Helper()
	service := unit(t, p.root, "memo.service")
	for _, d := range service["Service.RuntimeDirectory"] {
		dir := filepath.Join(p.runtime, d)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Chown(dir, p.uid, -1); err != nil {
			t.Fatal(err)
		}
	}
	command := strings.Fields(service["Service.ExecStart"][0])
	cmd := p.as(exec.Command(filepath.Join(p.root, command[0]), command[1:]...))
	cmd.Env = append([]string{}, p.env...)
	for _, set := range service["Service.Environment"] {
		cmd.Env = append(cmd.Env, strings.ReplaceAll(set, "%t", p.runtime))
	}
	return cmd
}

// start does what systemd does for memo.service. more comes after the unit's environment.
func (p *person) start(t *testing.T, more ...string) *memo {
	t.Helper()
	notify := filepath.Join(p.runtime, "notify")
	_ = os.Remove(notify)
	bell, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: notify, Net: "unixgram"})
	if err != nil {
		t.Fatal(err)
	}
	defer bell.Close()
	if err := os.Chown(notify, p.uid, -1); err != nil {
		t.Fatal(err)
	}

	m := &memo{T: t, person: p, cmd: p.command(t), log: &output{}, ended: make(chan struct{})}
	m.cmd.Env = append(append(m.cmd.Env, "NOTIFY_SOCKET="+notify), more...)
	m.cmd.Stdout, m.cmd.Stderr = m.log, m.log
	begin := time.Now()
	if err := m.cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = m.cmd.Wait(); close(m.ended) }()
	t.Cleanup(func() {
		m.stop()
		if t.Failed() {
			t.Logf("what Memo wrote:\n%s", tail(m.log.String(), 6000))
		}
	})

	_ = bell.SetReadDeadline(begin.Add(60 * time.Second))
	for buf := make([]byte, 4096); ; {
		n, err := bell.Read(buf)
		if err != nil {
			t.Fatalf("Memo did not say that it is ready: %v", err)
		}
		if strings.Contains(string(buf[:n]), "READY=1") {
			break
		}
	}
	m.ready = time.Since(begin)
	raw, err := os.ReadFile(m.address())
	if err != nil {
		t.Fatalf("ready, but no address: %v", err)
	}
	m.url = strings.TrimSpace(string(raw))
	return m
}

func (m *memo) address() string { return filepath.Join(m.person.runtime, "memo/address") }

// key is read for every request, as everybody has to who talks to Memo.
func (p *person) key() string {
	raw, _ := os.ReadFile(filepath.Join(p.runtime, "memo/token"))
	return string(raw)
}

// request is one with the key.
func (m *memo) request(ctx context.Context, method, path string, body any) (*http.Request, error) {
	raw, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, method, m.url+path, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if key := m.person.key(); key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	return req, nil
}

// stop ends Memo as systemd does and returns how long that took.
func (m *memo) stop() time.Duration {
	begin := time.Now()
	_ = m.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case <-m.ended:
	case <-time.After(20 * time.Second): // TimeoutStopSec
		m.Error("Memo did not stop in 20 seconds")
		_ = m.cmd.Process.Kill()
		<-m.ended
	}
	return time.Since(begin)
}

// call sends one request; out may be nil.
func (m *memo) call(method, path string, body, out any) {
	m.Helper()
	req, err := m.request(m.Context(), method, path, body)
	if err != nil {
		m.Fatal(err)
	}
	resp, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
	if err != nil {
		m.Fatal(err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		m.Fatalf("%s %s: %d %s", method, path, resp.StatusCode, answer)
	}
	if out != nil {
		if err := json.Unmarshal(answer, out); err != nil {
			m.Fatalf("%s %s: %v in %s", method, path, err, answer)
		}
	}
}

// events reads server-sent events until the stream ends or each returns false.
func (m *memo) events(ctx context.Context, method, path string, body any, each func(data []byte) bool) error {
	req, err := m.request(ctx, method, path, body)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		answer, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: %d %s", path, resp.StatusCode, answer)
	}
	lines := bufio.NewScanner(resp.Body)
	lines.Buffer(nil, 4<<20)
	for lines.Scan() {
		if data, ok := bytes.CutPrefix(lines.Bytes(), []byte("data: ")); ok && !each(data) {
			return nil
		}
	}
	return lines.Err()
}

// memory returns the resident memory of Memo and the part of it that no file backs, in MB.
func (m *memo) memory() (resident, own float64) {
	m.Helper()
	raw, err := os.ReadFile("/proc/" + strconv.Itoa(m.cmd.Process.Pid) + "/status")
	if err != nil {
		m.Fatal(err)
	}
	for line := range strings.Lines(string(raw)) {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		kb, _ := strconv.ParseFloat(f[1], 64)
		switch f[0] {
		case "VmRSS:":
			resident = kb / 1024
		case "RssAnon:":
			own = kb / 1024
		}
	}
	return resident, own
}

func tail(s string, n int) string {
	if len(s) > n {
		return "…" + s[len(s)-n:]
	}
	return s
}

func eventually(t *testing.T, what string, within time.Duration, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(within); !ok(); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Errorf("within %s: %s", within, what)
			return
		}
	}
}
