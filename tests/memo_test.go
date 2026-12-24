// Package tests starts the packaged Memo as its unit does and talks to it as the desktop does.
package tests

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"memo-package/tests/pretend"
)

const (
	asked    = "Bluetooth kulaklığım bağlanmıyor, yeniden başlatır mısın?"
	restart  = `{"action":"restart","unit":"bluetooth.service"}`
	looking  = "Bluetooth hizmetini yeniden başlatacağım. "
	approve  = "Bunun için onayın gerekiyor: Ctrl+Alt+Shift+Esc tuşlarına bas. "
	finished = "Bluetooth yeniden başlatıldı, kulaklığını şimdi bağlayabilirsin."
)

// model does what a good model does: it loads the tools it needs, uses one, tells the person
// about the approval and waits, and says what came out.
func model(q pretend.Question) pretend.Answer {
	use := map[string]string{"sys_systemd_manage": restart}
	switch {
	case len(q.Tools) == 0: // a title for the chat, facts worth keeping
		return pretend.Answer{Text: "Bluetooth"}
	case strings.Contains(q.Asked(), "say"):
		return pretend.Answer{Text: strings.Repeat("bir iki üç ", 200), Pause: 50 * time.Millisecond}
	case !strings.Contains(q.Asked(), "Bluetooth"):
		return pretend.Answer{Text: "Merhaba."}
	case q.Tool("sys_systemd_manage") == "":
		return pretend.Answer{Tools: map[string]string{"load_tools": `{"groups":["os"]}`}}
	}
	answers := q.Results()
	last := ""
	if len(answers) > 0 {
		last = answers[len(answers)-1]
	}
	switch {
	case strings.Contains(last, `"status":"pending_approval"`):
		return pretend.Answer{Text: approve, Tools: use}
	case strings.Contains(last, `"status":"ok"`):
		return pretend.Answer{Text: finished}
	}
	return pretend.Answer{Text: looking, Tools: use}
}

// connect gives Memo the pretend provider, as the window does.
func (m *memo) connect(p *pretend.Provider) {
	m.Helper()
	m.call("PUT", "/api/providers", map[string]any{"type": "custom", "name": "Pretend", "base_url": p.URL + "/v1",
		"api_key": "pretend-key", "model": "pretend-1", "enabled": true}, nil)
	m.call("PUT", "/api/providers/active", map[string]string{"provider": "Pretend"}, nil)
}

type step struct{ ID, State, Found string }

type event struct {
	Type, Tool, Result, Content string
	Args                        map[string]any
	Step                        *step
}

func (m *memo) newChat() string {
	m.Helper()
	var chat struct{ ID string }
	m.call("POST", "/api/chats/new", map[string]bool{"activate": false}, &chat)
	if chat.ID == "" {
		m.Fatal("a new chat has no id")
	}
	return chat.ID
}

// ask sends a message the way hale-session does.
func (m *memo) ask(chat, message string) (answer string, events []event) {
	m.Helper()
	ctx, cancel := context.WithTimeout(m.Context(), time.Minute)
	defer cancel()
	done := false
	err := m.events(ctx, "POST", "/api/send/stream", map[string]string{"message": message, "chat_id": chat}, func(data []byte) bool {
		var c struct {
			Content, Error string
			Done           bool
			FinishReason   string `json:"finish_reason"`
		}
		if err := json.Unmarshal(data, &c); err != nil {
			m.Errorf("unreadable line %s: %v", data, err)
			return false
		}
		switch {
		case c.Error != "":
			m.Errorf("the answer failed: %s", c.Error)
		case c.FinishReason == "agent_event":
			var e event
			if err := json.Unmarshal([]byte(c.Content), &e); err != nil {
				m.Errorf("unreadable event %s: %v", c.Content, err)
			}
			events = append(events, e)
		case c.FinishReason == "":
			answer += c.Content
		}
		done = c.Done
		return !done
	})
	if err != nil || !done {
		m.Fatalf("the stream ended early: %v", err)
	}
	return answer, events
}

type activity struct {
	State    string `json:"state"`
	ToolName string `json:"tool_name"`
	Action   string `json:"action"`
}

// watch collects what Memo says about itself until the test ends.
func (m *memo) watch() func() []activity {
	var mu sync.Mutex
	var seen []activity
	first := make(chan struct{})
	once := sync.OnceFunc(func() { close(first) })
	go func() {
		_ = m.events(m.Context(), "GET", "/api/mascot/activity?stream=1", nil, func(data []byte) bool {
			var a activity
			if json.Unmarshal(data, &a) == nil {
				mu.Lock()
				seen = append(seen, a)
				mu.Unlock()
				once()
			}
			return true
		})
	}()
	select {
	case <-first:
	case <-time.After(5 * time.Second):
		m.Fatal("no word about what Memo is doing")
	}
	return func() []activity { mu.Lock(); defer mu.Unlock(); return slices.Clone(seen) }
}

// files lists a tree with sizes and times of change.
func files(t *testing.T, root string) map[string]string {
	t.Helper()
	list := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err == nil {
			list[path] = info.ModTime().String() + info.Mode().String()
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return list
}

// A person asks for something that needs approval: the message goes to the model, the tool
// to the system service, the question to the person, and everything can be followed.
func TestAskForSomething(t *testing.T) {
	p := login(t)
	program := filepath.Join(p.root, "usr/lib/memo")
	before := files(t, program)
	socket := filepath.Join(p.runtime, "sysd.sock")
	sysd, err := pretend.NewSysd(socket, func(a pretend.Action, n int) pretend.Decision {
		if n == 1 {
			return pretend.Decision{Status: "pending_approval", Ring: 2}
		}
		return pretend.Decision{Status: "ok", Ring: 2, SnapshotID: "01JFX0000000000000000000", UndoAvailable: true}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sysd.Close()
	sysd.Hold = 700 * time.Millisecond
	provider := pretend.NewProvider(model)
	defer provider.Close()

	m := p.start(t, "KORTEKS_SYSD_SOCKET="+socket)
	time.Sleep(3 * time.Second)
	rest, restOwn := m.memory()
	m.connect(provider)
	watched := m.watch()

	answer, events := m.ask(m.newChat(), asked)
	if !strings.HasSuffix(answer, finished) {
		t.Errorf("answer = %q", answer)
	}

	// The steps, as the desktop shows them: the restart is one line from beginning to end,
	// loading the tools is none.
	states := map[string][]string{}
	var order []string
	for _, e := range events {
		if e.Step == nil {
			continue
		}
		if _, known := states[e.Step.ID]; !known {
			order = append(order, e.Step.ID)
		}
		s := states[e.Step.ID]
		if len(s) == 0 || s[len(s)-1] != e.Step.State {
			states[e.Step.ID] = append(s, e.Step.State)
		}
	}
	if len(order) != 1 || strings.Join(states[order[0]], " ") != "working waiting done" {
		t.Errorf("steps %v went through %v", order, states)
	}

	// What the system service heard: the same request twice, in the person's words, and no
	// claim that it was approved.
	actions := sysd.Actions()
	if len(actions) != 2 {
		t.Fatalf("the system service was asked %d times", len(actions))
	}
	for _, a := range actions {
		if a.Tool != "sys_systemd_manage" || a.Action != "restart" || a.Args["unit"] != "bluetooth.service" || a.Reason != asked || a.Approved != nil {
			t.Errorf("the system service was asked for %+v", a)
		}
	}

	// What the model was told.
	for _, q := range provider.Questions() {
		if text := q.Tool("sys_systemd_manage"); text != "" && !(strings.Contains(text, "pending_approval") && strings.Contains(text, "Ctrl+Alt+Shift+Esc")) {
			t.Errorf("the tool does not explain the approval: %s", text)
		}
	}
	if keys := provider.Keys(); len(keys) != 1 || keys["pretend-key"] == 0 {
		t.Errorf("keys used: %v", keys)
	}

	// What the sky and the field of the desktop saw.
	eventually(t, "Memo rests again", 5*time.Second, func() bool {
		seen := watched()
		return len(seen) > 2 && seen[len(seen)-1].State == "idle"
	})
	seen := watched()
	for _, want := range []activity{{State: "idle"}, {"tool", "sys_systemd_manage", "restart"}, {"waiting", "sys_systemd_manage", "restart"}} {
		if !slices.Contains(seen, want) {
			t.Errorf("never seen: %+v in %+v", want, seen)
		}
	}

	after, afterOwn := m.memory()
	t.Logf("ready after %s; memory at rest %.1f MB (%.1f its own), after the request %.1f MB (%.1f its own)",
		m.ready.Round(time.Millisecond), rest, restOwn, after, afterOwn)
	if m.ready > 5*time.Second || rest > 90 || after > 130 {
		t.Error("heavier or slower than Memo has to be")
	}
	if took := m.stop(); took > 5*time.Second {
		t.Errorf("stopping took %s", took)
	}
	if _, err := os.Stat(m.address()); !os.IsNotExist(err) {
		t.Errorf("the address is still there: %v", err)
	}
	for path, was := range files(t, program) {
		if before[path] != was {
			t.Errorf("Memo wrote beside its program: %s", path)
		}
	}
	for _, line := range []string{"pretend-key", asked} {
		if strings.Contains(m.log.String(), line) {
			t.Errorf("the journal holds %q", line)
		}
	}
}

// The person changes their mind: the work ends, down to the provider. Closing the stream
// alone does not end it.
func TestStop(t *testing.T) {
	p := login(t)
	provider := pretend.NewProvider(model)
	defer provider.Close()
	m := p.start(t)
	m.connect(provider)
	watched := m.watch()

	chat := m.newChat()
	pieces := 0
	err := m.events(t.Context(), "POST", "/api/send/stream", map[string]string{"message": "yüze kadar say", "chat_id": chat},
		func([]byte) bool { pieces++; return pieces < 10 })
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(500 * time.Millisecond)
	if provider.Left() > 0 {
		t.Error("closing the stream ended the work")
	}
	var answer struct{ Stopped bool }
	m.call("POST", "/api/chats/stop", map[string]string{"chat_id": chat}, &answer)
	if !answer.Stopped {
		t.Error("nothing was stopped")
	}
	eventually(t, "the provider is told to stop", 3*time.Second, func() bool { return provider.Left() == 1 })
	eventually(t, "Memo rests", 3*time.Second, func() bool { seen := watched(); return seen[len(seen)-1].State == "idle" })
}
