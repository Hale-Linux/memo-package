package tests

import "testing"

type welcome struct {
	Show      bool
	Mode      string
	Service   string
	Catalogue struct{ Choices []any }
}

// The welcome begins where the setup ended, takes a choice, and comes once.
func TestWelcome(t *testing.T) {
	p := login(t)
	if a, code := p.setup(t, `{"mode":"free"}`); code != 0 {
		t.Fatalf("free: %v, exit %d", a, code)
	}
	m := p.start(t)
	var w welcome
	m.call("GET", "/api/welcome", nil, &w)
	if !w.Show || w.Mode != "free" || len(w.Catalogue.Choices) != 6 {
		t.Fatalf("%+v", w)
	}
	var answer struct{ OK bool }
	m.call("POST", "/api/welcome", map[string]any{"choice": map[string]any{"mode": "agents", "agents": []string{"opencode"}}}, &answer)
	w = welcome{}
	if m.call("GET", "/api/welcome", nil, &w); !answer.OK || w.Mode != "agents" {
		t.Errorf("after another choice: %+v, %+v", answer, w)
	}
	m.call("POST", "/api/welcome", map[string]any{"done": true}, nil)
	w = welcome{}
	if m.call("GET", "/api/welcome", nil, &w); w.Show {
		t.Error("it comes again")
	}
}
