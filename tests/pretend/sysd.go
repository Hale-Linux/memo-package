package pretend

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

// Action is a request to the system service (contract 3.1).
type Action struct {
	Tool         string            `json:"tool"`
	Action       string            `json:"action"`
	Args         map[string]string `json:"args"`
	TargetSubvol string            `json:"target_subvol"`
	Approved     *bool             `json:"approved"`
	Reason       string            `json:"reason"`
}

// Decision is its answer.
type Decision struct {
	Status        string `json:"status"`
	Ring          int    `json:"ring"`
	Output        string `json:"output"`
	Reason        string `json:"reason"`
	SnapshotID    string `json:"snapshot_id"`
	UndoAvailable bool   `json:"undo_available"`
}

// Sysd listens where haled does. Decide answers the n-th time (from 1) the same action is
// asked for.
type Sysd struct {
	Decide func(a Action, n int) Decision
	Hold   time.Duration // how long a question for approval stays open

	server  *http.Server
	mu      sync.Mutex
	actions []Action
	times   map[string]int
}

// NewSysd starts it on a Unix socket at path.
func NewSysd(path string, decide func(a Action, n int) Decision) (*Sysd, error) {
	_ = os.Remove(path)
	l, err := net.Listen("unix", path)
	if err != nil {
		return nil, err
	}
	s := &Sysd{Decide: decide, times: map[string]int{}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/health", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("POST /v1/execute", s.execute)
	s.server = &http.Server{Handler: mux}
	go func() { _ = s.server.Serve(l) }()
	return s, nil
}

// Close stops it.
func (s *Sysd) Close() { _ = s.server.Close() }

// Actions returns what was asked for so far.
func (s *Sysd) Actions() []Action {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Action(nil), s.actions...)
}

func (s *Sysd) execute(w http.ResponseWriter, r *http.Request) {
	var a Action
	if err := json.NewDecoder(r.Body).Decode(&a); err != nil || a.Tool == "" || a.Action == "" {
		http.Error(w, `{"error":"bad request"}`, http.StatusBadRequest)
		return
	}
	same, _ := json.Marshal([]any{a.Tool, a.Action, a.Args, a.TargetSubvol, a.Reason})
	s.mu.Lock()
	s.actions = append(s.actions, a)
	s.times[string(same)]++
	n := s.times[string(same)]
	s.mu.Unlock()
	d := s.Decide(a, n)
	if d.Status == "pending_approval" {
		select {
		case <-r.Context().Done():
			return
		case <-time.After(s.Hold):
		}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(d)
}
