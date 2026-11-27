package synthesis

import (
	"sync"
	"time"
)

// Variant is one surviving (or winning) payload, recorded against the target
// and parameter it was grown for.
type Variant struct {
	Target   string    `json:"target"`
	Param    string    `json:"param"`
	Payload  string    `json:"payload"`
	Status   int       `json:"status"`
	Bypass   bool      `json:"bypass"`
	Reasons  []string  `json:"reasons,omitempty"`
	IntentID int64     `json:"intent_id,omitempty"`
	FoundAt  time.Time `json:"found_at"`
}

// Store is the shared context store (3B.4): successful variants are written
// here, tagged with the target and param, and read back by any other worker in
// the process — the recon worker can reuse a payload the synthesis worker
// already proved out instead of rediscovering it.
type Store struct {
	mu    sync.RWMutex
	byKey map[string][]Variant
	limit int
}

// NewStore returns an empty store keeping at most limit variants per key.
func NewStore(limit int) *Store {
	if limit <= 0 {
		limit = 64
	}
	return &Store{byKey: map[string][]Variant{}, limit: limit}
}

func variantKey(target, param string) string { return target + "\x00" + param }

// Put appends a variant for (target, param), newest first, capped at the
// store's per-key limit.
func (s *Store) Put(v Variant) {
	if s == nil || v.Target == "" {
		return
	}
	if v.FoundAt.IsZero() {
		v.FoundAt = time.Now().UTC()
	}
	key := variantKey(v.Target, v.Param)
	s.mu.Lock()
	defer s.mu.Unlock()
	list := s.byKey[key]
	list = append([]Variant{v}, list...)
	if len(list) > s.limit {
		list = list[:s.limit]
	}
	s.byKey[key] = list
}

// Get returns the variants recorded for (target, param), newest first.
func (s *Store) Get(target, param string) []Variant {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Variant, len(s.byKey[variantKey(target, param)]))
	copy(out, s.byKey[variantKey(target, param)])
	return out
}

// All returns every stored variant, newest first.
func (s *Store) All() []Variant {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []Variant
	for _, list := range s.byKey {
		out = append(out, list...)
	}
	return out
}

// Len reports how many (target, param) keys are held.
func (s *Store) Len() int {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.byKey)
}

// shared is the process-wide context store every worker reads and writes.
var shared = NewStore(64)

// Shared returns the process-wide store (3B.4).
func Shared() *Store { return shared }

// ResetShared replaces the process-wide store (tests).
func ResetShared() *Store {
	shared = NewStore(64)
	return shared
}
