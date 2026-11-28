package server

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/xspeen/m-gear/intercept"
)

// quarantineRequest is the body of POST /api/operator/quarantine. TTLSeconds
// must be positive: a quarantine that never expires is a scope change, so the
// operator has to keep renewing it deliberately.
type quarantineRequest struct {
	Host       string `json:"host"`
	Reason     string `json:"reason"`
	TTLSeconds int    `json:"ttl_seconds"`
}

// operatorListQuarantine handles GET /api/operator/quarantine (3E.2): the
// active no-go hosts, newest first.
func (s *Server) operatorListQuarantine(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"entries": intercept.ListQuarantine()})
}

// operatorAddQuarantine handles POST /api/operator/quarantine (3E.1): put a
// host (or "*.suffix" pattern) on the no-go list for ttl seconds. Enforced at
// the target gate for every worker, not only the one the operator is watching.
func (s *Server) operatorAddQuarantine(w http.ResponseWriter, r *http.Request) {
	var req quarantineRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "bad json: "+err.Error())
		return
	}
	host := strings.TrimSpace(req.Host)
	if host == "" {
		writeErr(w, http.StatusBadRequest, "host is required")
		return
	}
	if len([]rune(host)) > 253 {
		writeErr(w, http.StatusBadRequest, "host is too long")
		return
	}
	ttl := time.Duration(req.TTLSeconds) * time.Second
	if ttl <= 0 {
		writeErr(w, http.StatusBadRequest, "ttl_seconds must be positive")
		return
	}
	entry, err := intercept.AddQuarantine(host, req.Reason, ttl)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, entry)
}

// operatorRemoveQuarantine handles DELETE /api/operator/quarantine?host=…:
// lift the entry early. Expiry already lifts it; this is the impatient path.
func (s *Server) operatorRemoveQuarantine(w http.ResponseWriter, r *http.Request) {
	host := strings.TrimSpace(r.URL.Query().Get("host"))
	if host == "" {
		writeErr(w, http.StatusBadRequest, "host is required")
		return
	}
	if !intercept.RemoveQuarantine(host) {
		writeErr(w, http.StatusNotFound, "no quarantine entry for that host")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "host": strings.ToLower(host)})
}
