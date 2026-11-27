package server

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
)

// operatorPriority maps the API's priority name onto the node priority the
// frontier orders by (0-10; the planner's default is 5). "high" puts the
// injected intent ahead of everything the planner queued, which is what makes
// the channel bypass the planner queue (3C.2).
func operatorPriority(p string) int {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case "low":
		return 2
	case "normal", "medium":
		return 5
	case "high", "":
		return 9
	default:
		return 9
	}
}

// operatorInjectRequest is the body of POST /api/operator/inject.
type operatorInjectRequest struct {
	Directive    string `json:"directive"`
	TargetWorker string `json:"target_worker"` // null/empty = next available worker
	Priority     string `json:"priority"`
	// TaskID is optional: with several running tasks the caller must say which
	// one to inject into. With one running task it is implied.
	TaskID string `json:"task_id"`
}

// operatorInject handles POST /api/operator/inject (3C.1). It creates a
// high-priority intent that skips the planner queue and is claimed by the next
// available worker — or by the named worker when target_worker is set.
// Auth: the same session auth as the rest of the API (requireAuth wraps mux).
func (s *Server) operatorInject(w http.ResponseWriter, r *http.Request) {
	var req operatorInjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	directive := strings.TrimSpace(req.Directive)
	if directive == "" {
		writeErr(w, http.StatusBadRequest, "directive is required")
		return
	}
	if len([]rune(directive)) > 4000 {
		writeErr(w, http.StatusBadRequest, "directive must not exceed 4000 characters")
		return
	}
	target := strings.TrimSpace(req.TargetWorker)

	taskID := strings.TrimSpace(req.TaskID)
	if taskID == "" {
		taskID = strings.TrimSpace(r.URL.Query().Get("task_id"))
	}
	t, ok := s.resolveInjectTask(w, taskID)
	if !ok {
		return // resolveInjectTask already wrote the response
	}
	if t.Store == nil {
		writeErr(w, http.StatusConflict, "task store unavailable")
		return
	}

	payload := map[string]any{
		"summary":            "Operator directive: " + directive,
		"operator_directive": directive,
	}
	if target != "" {
		payload["target_worker"] = target
	}
	prio := operatorPriority(req.Priority)

	id, err := t.Store.AddIntent(payload, prio, nil, "operator")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Operator intents join the hypothesis DAG like any other claim, so the
	// falsification memory covers them too.
	if taskNum, err := parseTaskID(t.ID); err == nil {
		if _, herr := t.Store.AddHypothesis(taskNum, id, directive, "Success looks like: "+directive); herr != nil {
			log.Printf("[operator] hypothesis write failed for injected intent %d: %v", id, herr)
		}
	}

	log.Printf("[operator] injected intent %d into task %s (priority %d, target worker %q)",
		id, t.ID, prio, target)
	writeJSON(w, http.StatusCreated, map[string]any{
		"intent_id":     id,
		"task_id":       t.ID,
		"priority":      prio,
		"target_worker": target,
		"directive":     directive,
	})
}

// resolveInjectTask picks the injection target: an explicit id, or the single
// running task. It writes the error response itself and reports ok=false.
func (s *Server) resolveInjectTask(w http.ResponseWriter, taskID string) (*Task, bool) {
	if taskID != "" {
		t, ok := s.m.Task(taskID)
		if !ok {
			writeErr(w, http.StatusNotFound, "task not found")
			return nil, false
		}
		return t, true
	}
	var running []*Task
	for _, t := range s.m.List() {
		if s.resolvedTaskStatus(t) == "running" {
			running = append(running, t)
		}
	}
	switch len(running) {
	case 1:
		return running[0], true
	case 0:
		writeErr(w, http.StatusConflict, "no running task to inject into")
		return nil, false
	default:
		ids := make([]string, 0, len(running))
		for _, t := range running {
			ids = append(ids, t.ID)
		}
		writeErr(w, http.StatusConflict, "several running tasks, pass task_id (one of: "+strings.Join(ids, ", ")+")")
		return nil, false
	}
}
