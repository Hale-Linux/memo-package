package tests

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"memo-package/tests/pretend"
)

// agent is a pretend agent that talks to Memo the way its settings tell it to.
type agent struct {
	*testing.T
	in   *json.Encoder
	out  *bufio.Scanner
	next int
}

func (a *agent) ask(method string, params any) map[string]any {
	a.Helper()
	a.next++
	if err := a.in.Encode(map[string]any{"jsonrpc": "2.0", "id": a.next, "method": method, "params": params}); err != nil {
		a.Fatal(err)
	}
	for a.out.Scan() {
		var answer struct {
			ID     any
			Result map[string]any
			Error  any
		}
		if err := json.Unmarshal(a.out.Bytes(), &answer); err != nil {
			a.Fatalf("%s: %v", a.out.Bytes(), err)
		}
		if answer.ID != float64(a.next) { // Memo asks and tells things too
			continue
		}
		if answer.Error != nil {
			a.Fatalf("%s: %v", method, answer.Error)
		}
		return answer.Result
	}
	a.Fatalf("%s: no answer: %v", method, a.out.Err())
	return nil
}

// call uses a tool and returns what it said.
func (a *agent) call(tool string, args map[string]any) (text string, failed bool) {
	a.Helper()
	r := a.ask("tools/call", map[string]any{"name": tool, "arguments": args})
	raw, _ := json.Marshal(r["content"])
	failed, _ = r["isError"].(bool)
	return string(raw), failed
}

// Whoever wants no Memo at all still gives their agent its tools: no model, no account and
// no wizard, and an agent that appears is connected by itself.
func TestAgentsWithoutAModel(t *testing.T) {
	p := login(t)
	a, code := p.setup(t, `{"mode":"agents","agents":["opencode"]}`)
	if code != 0 || a["ok"] != true || a["configured"] != false {
		t.Fatalf("agents: %v, exit %d", a, code)
	}
	if a, _ := p.setup(t, "", "status"); a["configured"] != false || a["mode"] != "agents" {
		t.Errorf("status: %v", a)
	}

	// It is there already, so nothing is fetched.
	bin := filepath.Join(p.home, ".local/bin")
	settings := filepath.Join(p.home, ".config/opencode")
	for _, d := range []string{bin, settings} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(p.runtime, "sysd.sock")
	sysd, err := pretend.NewSysd(socket, func(pretend.Action, int) pretend.Decision {
		return pretend.Decision{Status: "ok", Ring: 1, Output: "bluetooth is running"}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer sysd.Close()
	m := p.start(t, "KORTEKS_SYSD_SOCKET="+socket)
	var onboarding map[string]any
	m.call("GET", "/api/onboarding", nil, &onboarding)
	if onboarding["completed"] != true {
		t.Errorf("the wizard would come up: %v", onboarding)
	}

	service := unit(t, p.root, "memo-agents.service")
	follow := strings.Fields(service["Service.ExecStart"][0])
	for range 2 {
		cmd := p.as(exec.Command(filepath.Join(p.root, follow[0]), follow[1:]...))
		cmd.Env = append(append([]string{}, p.env...), service["Service.Environment"]...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("follow: %v: %s", err, out)
		}
	}

	raw, err := os.ReadFile(filepath.Join(settings, "opencode.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MCP map[string]struct {
			Command     []string
			Environment map[string]string
		}
	}
	if err := json.Unmarshal(raw, &config); err != nil || len(config.MCP) != 1 {
		t.Fatalf("%v: %s", err, raw)
	}
	for _, server := range config.MCP {
		cmd := p.as(exec.Command(server.Command[0], server.Command[1:]...))
		cmd.Env = append(append([]string{}, p.env...), "KORTEKS_SYSD_SOCKET="+socket)
		for k, v := range server.Environment {
			cmd.Env = append(cmd.Env, k+"="+v)
		}
		in, _ := cmd.StdinPipe()
		out, _ := cmd.StdoutPipe()
		cmd.Stderr = m.log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = in.Close(); _ = cmd.Wait() }()
		agent := &agent{T: t, in: json.NewEncoder(in), out: bufio.NewScanner(out)}
		agent.out.Buffer(nil, 4<<20)
		agent.ask("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{},
			"clientInfo": map[string]string{"name": "Memo", "version": "1"}})
		_ = agent.in.Encode(map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
		tools, _ := json.Marshal(agent.ask("tools/list", map[string]any{}))
		for _, want := range []string{"memory_search", "memory_save", "web_search", "get_calendar_events", "sys_systemd_manage"} {
			if !strings.Contains(string(tools), `"`+want+`"`) {
				t.Errorf("the agent does not see %s", want)
			}
		}
		if said, failed := agent.call("memory_search", map[string]any{"query": "coffee"}); failed {
			t.Errorf("memory: %s", said)
		}
		said, failed := agent.call("sys_systemd_manage", map[string]any{"action": "status", "unit": "bluetooth.service", "reason": "The headphones do not connect."})
		if failed || !strings.Contains(said, "bluetooth is running") {
			t.Errorf("system: %s", said)
		}
	}
	// It calls itself Memo; the approval screen has to say who it is.
	actions := sysd.Actions()
	if len(actions) != 1 || !strings.HasPrefix(strings.ToLower(actions[0].Reason), "opencode") || !strings.Contains(actions[0].Reason, "headphones") || actions[0].Approved != nil {
		t.Errorf("the system service was asked for %+v", actions)
	}
}
