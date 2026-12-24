// Package pretend holds stand-ins for the two things Memo talks to: a model provider on the
// internet and the system service of Hale.
package pretend

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"
)

// Message is one message of a chat, as far as the tests look at it.
type Message struct {
	Role       string     `json:"role"`
	Content    any        `json:"content"`
	ToolCallID string     `json:"tool_call_id"`
	ToolCalls  []ToolCall `json:"tool_calls"`
}

// Text is the content as plain text, also when it comes in parts.
func (m Message) Text() string {
	switch c := m.Content.(type) {
	case string:
		return c
	case []any:
		var b strings.Builder
		for _, part := range c {
			if p, ok := part.(map[string]any); ok {
				if s, ok := p["text"].(string); ok {
					b.WriteString(s)
				}
			}
		}
		return b.String()
	}
	return ""
}

// ToolCall is a tool the model wants to use.
type ToolCall struct {
	Index    int    `json:"index"`
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Question is one request to the model.
type Question struct {
	Model    string    `json:"model"`
	Stream   bool      `json:"stream"`
	Messages []Message `json:"messages"`
	Tools    []struct {
		Function struct {
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"function"`
	} `json:"tools"`
	done <-chan struct{}
}

// Tool returns the description of a tool that came with the question, "" when it did not.
func (q Question) Tool(name string) string {
	for _, t := range q.Tools {
		if t.Function.Name == name {
			return t.Function.Description
		}
	}
	return ""
}

// Results returns what the tools answered since the last message of the person.
func (q Question) Results() (results []string) {
	for _, m := range q.Messages {
		switch m.Role {
		case "user":
			results = nil
		case "tool":
			results = append(results, m.Text())
		}
	}
	return results
}

// Asked returns the last message of the person.
func (q Question) Asked() (text string) {
	for _, m := range q.Messages {
		if m.Role == "user" {
			text = m.Text()
		}
	}
	return text
}

// Answer is what the model says to a question: text, tools to use, or both.
type Answer struct {
	Text  string
	Tools map[string]string // name: arguments as JSON
	Pause time.Duration     // between two words
}

// Provider is a server with the interface of OpenAI and a model that does what Think says.
type Provider struct {
	*httptest.Server
	Think func(Question) Answer

	mu        sync.Mutex
	questions []Question
	left      int
	keys      map[string]int
}

// NewProvider starts one.
func NewProvider(think func(Question) Answer) *Provider {
	p := &Provider{Think: think, keys: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"object": "list", "data": []any{
			map[string]any{"id": "pretend-1", "object": "model", "context_length": 64000}}})
	})
	mux.HandleFunc("POST /v1/chat/completions", p.answer)
	p.Server = httptest.NewServer(mux)
	return p
}

// Questions returns every question so far.
func (p *Provider) Questions() []Question {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]Question(nil), p.questions...)
}

// Left counts the answers nobody waited for to the end.
func (p *Provider) Left() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.left
}

// Keys returns the keys that were used and how often.
func (p *Provider) Keys() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	keys := make(map[string]int, len(p.keys))
	for k, n := range p.keys {
		keys[k] = n
	}
	return keys
}

func (p *Provider) answer(w http.ResponseWriter, r *http.Request) {
	var q Question
	if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
		http.Error(w, `{"error":{"message":"bad json"}}`, http.StatusBadRequest)
		return
	}
	q.done = r.Context().Done()
	p.mu.Lock()
	p.questions = append(p.questions, q)
	p.keys[strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")]++
	p.mu.Unlock()

	a := p.Think(q)
	calls := []ToolCall{}
	for name, arguments := range a.Tools {
		c := ToolCall{Index: len(calls), ID: fmt.Sprintf("call_%d_%d", len(q.Messages), len(calls)), Type: "function"}
		c.Function.Name, c.Function.Arguments = name, arguments
		calls = append(calls, c)
	}
	reason := "stop"
	if len(calls) > 0 {
		reason = "tool_calls"
	}
	usage := map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15}
	if !q.Stream {
		message := map[string]any{"role": "assistant", "content": a.Text}
		if len(calls) > 0 {
			message["tool_calls"] = calls
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "1", "object": "chat.completion", "model": q.Model, "usage": usage,
			"choices": []any{map[string]any{"index": 0, "message": message, "finish_reason": reason}}})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	send := func(delta map[string]any, finish any) bool {
		raw, _ := json.Marshal(map[string]any{"id": "1", "object": "chat.completion.chunk", "model": q.Model,
			"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finish}}})
		_, err := fmt.Fprintf(w, "data: %s\n\n", raw)
		w.(http.Flusher).Flush()
		return err == nil
	}
	for word := range strings.SplitAfterSeq(a.Text, " ") {
		if word == "" {
			continue
		}
		if !send(map[string]any{"content": word}, nil) || !p.pause(q, a.Pause) {
			p.mu.Lock()
			p.left++
			p.mu.Unlock()
			return
		}
	}
	if len(calls) > 0 {
		send(map[string]any{"tool_calls": calls}, nil)
	}
	send(map[string]any{}, reason)
	raw, _ := json.Marshal(map[string]any{"id": "1", "object": "chat.completion.chunk", "choices": []any{}, "usage": usage})
	fmt.Fprintf(w, "data: %s\n\ndata: [DONE]\n\n", raw)
}

func (p *Provider) pause(q Question, d time.Duration) bool {
	select {
	case <-q.done:
		return false
	default:
	}
	if d == 0 {
		return true
	}
	select {
	case <-q.done:
		return false
	case <-time.After(d):
		return true
	}
}
