package server

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/xspeen/m-gear/config"
)

// operatorHaltRequest is the body of POST /api/operator/halt (3D.3).
type operatorHaltRequest struct {
	Reason string `json:"reason"`
	// RevokeSessions defaults to true: a kill switch that leaves every session
	// alive has not actually stopped an operator-driven runaway. Set it to
	// false to halt work only.
	RevokeSessions *bool `json:"revoke_sessions"`
}

// operatorHalt is the kill switch. It pauses every non-terminal task (which
// stops the workers and any further intent claims), optionally revokes every
// live session by bumping the session version, and writes a teardown record to
// logs/teardown-<timestamp>.log so the halt leaves an audit trail on disk.
// Auth: the same session auth as the rest of the API.
func (s *Server) operatorHalt(w http.ResponseWriter, r *http.Request) {
	var req operatorHaltRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err.Error() != "EOF" {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "operator kill switch"
	}
	revoke := true
	if req.RevokeSessions != nil {
		revoke = *req.RevokeSessions
	}

	// 1 — halt the workers: every non-terminal task is paused, which stops its
	// workers and keeps claimNext from picking up anything new.
	var halted []string
	var failed []string
	for _, t := range s.m.List() {
		if isTerminalStatus(t.lifecycleSnapshot().Status) {
			continue
		}
		if _, err := s.applyTaskControl(t, "pause"); err != nil {
			if strings.Contains(err.Error(), "already paused") {
				halted = append(halted, t.ID+" (already paused)")
				continue
			}
			failed = append(failed, fmt.Sprintf("%s: %v", t.ID, err))
			continue
		}
		halted = append(halted, t.ID)
	}

	// 2 — revoke sessions. The version bump invalidates every JWT minted so
	// far; the caller's own session dies with them, which is the point.
	sessionsRevoked := false
	var version int64
	if revoke && s.m != nil && s.m.pg != nil {
		v, err := s.m.pg.BumpPasswordVersion(s.passwordVersionKey())
		if err != nil {
			log.Printf("[halt] session revocation failed (workers are still halted): %v", err)
			failed = append(failed, "session revocation: "+err.Error())
		} else {
			s.applyPasswordVersion(v)
			sessionsRevoked = true
			version = v
		}
	}

	// 3 — the on-disk teardown record.
	lines := []string{
		fmt.Sprintf("tasks_halted: %d", len(halted)),
		"halted_tasks: " + strings.Join(halted, ", "),
		fmt.Sprintf("failures: %d", len(failed)),
	}
	if len(failed) > 0 {
		lines = append(lines, "failed: "+strings.Join(failed, "; "))
	}
	if revoke {
		if sessionsRevoked {
			lines = append(lines, fmt.Sprintf("sessions_revoked: true (password_version=%d)", version))
		} else {
			lines = append(lines, "sessions_revoked: false (see failures)")
		}
	} else {
		lines = append(lines, "sessions_revoked: false (requested)")
	}
	logPath, lerr := writeTeardownLog(reason, lines)
	if lerr != nil {
		log.Printf("[halt] teardown log not written: %v", lerr)
		failed = append(failed, "teardown log: "+lerr.Error())
	}

	log.Printf("[halt] kill switch: reason=%q tasks_halted=%d sessions_revoked=%v log=%s",
		reason, len(halted), sessionsRevoked, logPath)

	status := http.StatusOK
	if len(failed) > 0 {
		status = http.StatusInternalServerError
	}
	writeJSON(w, status, map[string]any{
		"halted":           true,
		"reason":           reason,
		"tasks_halted":     halted,
		"sessions_revoked": sessionsRevoked,
		"password_version": version,
		"teardown_log":     logPath,
		"failures":         failed,
		"aggressive_mode":  config.AggressiveMode(),
	})
}
