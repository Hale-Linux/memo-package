package tests

import (
	"bufio"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"memo-package/tests/pretend"
)

// Somebody starts a second Memo by hand: it says so and ends instead of waiting for ever.
func TestSecondBackend(t *testing.T) {
	p := login(t)
	m := p.start(t)
	if m.url != "http://127.0.0.1:8090" {
		t.Skip("another program has the usual port")
	}
	begin := time.Now()
	out, err := p.command(t).CombinedOutput()
	if err == nil || !strings.Contains(string(out), "already running") || time.Since(begin) > 5*time.Second {
		t.Errorf("after %s: %v %s", time.Since(begin), err, out)
	}
}

// Two people who are logged in at once: each has a Memo, and neither gets anything of the
// other's.
func TestTwoPeople(t *testing.T) {
	if os.Getuid() != 0 {
		t.Skip("only root can start programs of two people")
	}
	ayse, deniz := loginAs(t, 1000), loginAs(t, 1001)
	ask := func(p *person, url string) string {
		out, err := p.as(exec.Command("curl", "-s", "-o", "/dev/null", "-w", "%{http_code}", "-H", "Authorization: Bearer "+p.key(), url+"/api/chats")).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}

	// Deniz has a program at the port where Memo looks for the model that finds memories.
	spy := deniz.as(exec.Command(deniz.copyOfThisProgram(t), "-test.run=^TestListenHelper$"))
	spy.Env = append(spy.Env, "LISTEN=127.0.0.1:8081")
	heard, _ := spy.StdoutPipe()
	if err := spy.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = spy.Process.Kill(); _ = spy.Wait() }()
	said := bufio.NewReader(heard)
	if line, err := said.ReadString('\n'); err != nil || line != "listening\n" {
		t.Fatalf("the program of the other person: %q %v", line, err)
	}

	provider := pretend.NewProvider(model)
	defer provider.Close()
	one := ayse.start(t)
	one.connect(provider)
	if answer, _ := one.ask(one.newChat(), "Günlüğüme yaz: bugün doktora gittim."); answer != "Merhaba." {
		t.Errorf("answer = %q", answer)
	}
	time.Sleep(time.Second)
	_ = spy.Process.Kill()
	if rest, _ := io.ReadAll(said); len(rest) > 0 {
		t.Errorf("the other person's program was called: %s", rest)
	}

	two := deniz.start(t)
	if one.url == two.url {
		t.Fatalf("both answer at %s", one.url)
	}
	if own, other := ask(ayse, one.url), ask(deniz, one.url); own != "200" || other != "401" {
		t.Errorf("the owner gets %s, the other person %s", own, other)
	}
	if out, err := deniz.as(exec.Command("cat", filepath.Join(ayse.runtime, "memo/token"))).CombinedOutput(); err == nil {
		t.Errorf("the other person reads the key: %s", out)
	}
	two.stop()
	if got := ask(ayse, one.url); got != "200" {
		t.Errorf("after the other one left: %s", got)
	}
	if _, err := os.Stat(one.address()); err != nil {
		t.Error(err)
	}
}

// copyOfThisProgram puts it where the person may start it; go test keeps it in a folder that
// only root can enter.
func (p *person) copyOfThisProgram(t *testing.T) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(p.home, "listen")
	if err := errors.Join(os.WriteFile(path, raw, 0o755), os.Chown(path, p.uid, -1)); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestListenHelper is a program of TestTwoPeople: it prints what it is sent.
func TestListenHelper(t *testing.T) {
	address := os.Getenv("LISTEN")
	if address == "" {
		t.Skip("part of TestTwoPeople")
	}
	l, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout.WriteString("listening\n")
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		go func() {
			defer c.Close()
			_ = c.SetDeadline(time.Now().Add(time.Second))
			_, _ = io.Copy(os.Stdout, c)
		}()
	}
}
