package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/xspeen/m-gear/db"
)

// steerRequest is the body of POST /api/operator/steer (3F.1).
type steerRequest struct {
	Directive string `json:"directive"`
	// TaskID empty/0 = every task (a global directive).
	TaskID string `json:"task_id"`
	// Rounds is the planning-round budget; 0 defaults to 3, clamped to 1..20.
	Rounds int `json:"rounds"`
	// TTLSeconds is an independent expiry on top of the round budget; 0 = none.
	TTLSeconds int `json:"ttl_seconds"`
}

// steerStore returns a store handle for steering queries. Steering rows are
// task- or global-scoped and never filtered by exploration id, so any handle
// (including the zero one) reads the same rows.
func (s *Server) steerStore() *db.ExplorationStore {
	return s.m.pg.Exploration(0)
}

// operatorSteer handles POST /api/operator/steer: write a directive the
// planner must see on its next rounds, without going through the worker
// injection channel.
func (s *Server) operatorSteer(w http.ResponseWriter, r *http.Request) {
	var req steerRequest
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
	rounds := req.Rounds
	if rounds == 0 {
		rounds = 3
	}
	if rounds < 1 {
		rounds = 1
	}
	if rounds > 20 {
		rounds = 20
	}
	var ttl time.Duration
	if req.TTLSeconds > 0 {
		ttl = time.Duration(req.TTLSeconds) * time.Second
	}
	var taskID int64
	if id := strings.TrimSpace(req.TaskID); id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "task_id must be a positive integer")
			return
		}
		taskID = n
	}
	entry, err := s.steerStore().AddSteering(taskID, directive, rounds, ttl)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, entry)
}

// operatorListSteering handles GET /api/operator/steer?task_id=…: the active
// directives for that task plus the global ones (task_id omitted = global
// rows only), newest first.
func (s *Server) operatorListSteering(w http.ResponseWriter, r *http.Request) {
	var taskID int64
	if id := strings.TrimSpace(r.URL.Query().Get("task_id")); id != "" {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || n < 0 {
			writeErr(w, http.StatusBadRequest, "task_id must be a positive integer")
			return
		}
		taskID = n
	}
	rows, err := s.steerStore().ActiveSteering(taskID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"steering": rows})
}

// operatorClearSteering handles DELETE /api/operator/steer?id=… or
// ?task_id=…: drop one directive by id, every directive of a task, or (with
// no parameter) every directive at all.
func (s *Server) operatorClearSteering(w http.ResponseWriter, r *http.Request) {
	var id, taskID int64
	if v := strings.TrimSpace(r.URL.Query().Get("id")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "id must be a positive integer")
			return
		}
		id = n
	}
	if v := strings.TrimSpace(r.URL.Query().Get("task_id")); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			writeErr(w, http.StatusBadRequest, "task_id must be a positive integer")
			return
		}
		taskID = n
	}
	n, err := s.steerStore().ClearSteering(taskID, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"cleared": n})
}
