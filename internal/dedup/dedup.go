package dedup

import "sync"

const (
	stateNone = iota
	stateInflight
	stateDone
)

// Set remembers ids so a Meta retry does not send a second DM.
// Completed ids are capped. In-flight ids stay until Complete or Release.
type Set struct {
	mu    sync.Mutex
	cap   int
	order []string
	state map[string]uint8
}

func New(capacity int) *Set {
	if capacity < 1 {
		capacity = 8192
	}
	return &Set{
		cap:   capacity,
		state: make(map[string]uint8),
	}
}

// Claim returns true when this caller owns the id.
func (s *Set) Claim(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state[id] != stateNone {
		return false
	}
	s.state[id] = stateInflight
	return true
}

// Complete keeps the id so later deliveries are ignored.
func (s *Set) Complete(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state[id] != stateInflight {
		return
	}
	s.state[id] = stateDone
	s.order = append(s.order, id)
	for len(s.order) > s.cap {
		old := s.order[0]
		s.order = s.order[1:]
		if s.state[old] == stateDone {
			delete(s.state, old)
		}
	}
}

// Release lets a failed send be tried again on a later webhook.
func (s *Set) Release(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state[id] == stateInflight {
		delete(s.state, id)
	}
}
