package db

import (
	"context"
	"database/sql"
	"time"
)

// Hypothesis is the falsifiable claim attached to an intent: what the planner
// believes about the target, and what success would look like if it is true.
//
// The task spec asked for uuid keys; this schema uses BIGSERIAL everywhere (see
// ARCHITECTURE.md), so task_id/intent_id are the same bigint keys the rest of
// the graph uses.
type Hypothesis struct {
	ID          int64      `json:"id"`
	TaskID      int64      `json:"task_id"`
	IntentID    int64      `json:"intent_id"`
	Statement   string     `json:"statement"`
	Predicted   string     `json:"predicted"`
	Status      string     `json:"status"` // open | confirmed | falsified
	EvidenceRef string     `json:"evidence_ref,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	ResolvedAt  *time.Time `json:"resolved_at,omitempty"`
}

// Hypothesis statuses. Kept as constants so the CHECK constraint and the Go
// side cannot drift apart.
const (
	HypOpen      = "open"
	HypConfirmed = "confirmed"
	HypFalsified = "falsified"
)

const hypothesisCols = `id, task_id, intent_id, statement, predicted, status,
	COALESCE(evidence_ref,''), created_at, resolved_at`

func scanHypothesis(row interface{ Scan(...any) error }) (Hypothesis, error) {
	var h Hypothesis
	err := row.Scan(&h.ID, &h.TaskID, &h.IntentID, &h.Statement, &h.Predicted,
		&h.Status, &h.EvidenceRef, &h.CreatedAt, &h.ResolvedAt)
	return h, err
}

// AddHypothesis writes the open claim for a freshly dispatched intent. It runs
// in the dispatch path, so the row exists before any worker can claim the
// intent.
func (s *ExplorationStore) AddHypothesis(taskID, intentID int64, statement, predicted string) (int64, error) {
	if taskID <= 0 || intentID <= 0 {
		return 0, nil // nothing to bind to (tests / cross-task tool sets)
	}
	var id int64
	err := s.db.QueryRow(`
INSERT INTO hypotheses(task_id, intent_id, statement, predicted, status)
VALUES ($1, $2, $3, $4, 'open') RETURNING id`,
		taskID, intentID, statement, predicted).Scan(&id)
	return id, err
}

// ResolveHypothesis writes a worker's verdict back onto the intent's claim.
// Only an open row is touched, so a re-run never re-opens a settled claim.
// Returns whether a row was updated.
func (s *ExplorationStore) ResolveHypothesis(intentID int64, status, evidenceRef string) (bool, error) {
	if intentID <= 0 {
		return false, nil
	}
	if status != HypConfirmed && status != HypFalsified {
		return false, nil
	}
	res, err := s.db.Exec(`
UPDATE hypotheses
   SET status = $1, evidence_ref = $2, resolved_at = now()
 WHERE intent_id = $3 AND status = 'open'`,
		status, evidenceRef, intentID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// FalsifiedHypotheses returns the most recently falsified claims for a task,
// newest first — the planner's "do not repeat" memory.
func (s *ExplorationStore) FalsifiedHypotheses(taskID int64, limit int) ([]Hypothesis, error) {
	if taskID <= 0 {
		return nil, nil
	}
	if limit <= 0 {
		limit = 10
	}
	rows, err := s.db.Query(`
SELECT `+hypothesisCols+`
  FROM hypotheses
 WHERE task_id = $1 AND status = 'falsified'
 ORDER BY resolved_at DESC NULLS LAST, id DESC
 LIMIT $2`, taskID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectHypotheses(rows)
}

// ListHypotheses returns every claim of a task for the DAG view, newest first.
func (s *ExplorationStore) ListHypotheses(taskID int64) ([]Hypothesis, error) {
	if taskID <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(`
SELECT `+hypothesisCols+`
  FROM hypotheses
 WHERE task_id = $1
 ORDER BY id DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectHypotheses(rows)
}

// ListOpenHypothesesByIntent returns the open claims of a set of intents (the
// UI's "which claims are still unresolved" query).
func (s *ExplorationStore) ListOpenHypothesesByIntent(taskID int64) ([]Hypothesis, error) {
	if taskID <= 0 {
		return nil, nil
	}
	rows, err := s.db.Query(`
SELECT `+hypothesisCols+`
  FROM hypotheses
 WHERE task_id = $1 AND status = 'open'
 ORDER BY id`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return collectHypotheses(rows)
}

func collectHypotheses(rows *sql.Rows) ([]Hypothesis, error) {
	var out []Hypothesis
	for rows.Next() {
		h, err := scanHypothesis(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// HypothesisForIntent returns the claim bound to one intent, or nil.
func (s *ExplorationStore) HypothesisForIntent(intentID int64) (*Hypothesis, error) {
	if intentID <= 0 {
		return nil, nil
	}
	row := s.db.QueryRow(`SELECT `+hypothesisCols+` FROM hypotheses WHERE intent_id=$1 ORDER BY id DESC LIMIT 1`, intentID)
	h, err := scanHypothesis(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &h, nil
}

// CountEvidenceForIntent counts the durable results an intent produced: its
// findings (findings.node_id) plus the fact/finding nodes it yielded. This is
// what "the prediction held" means for the write-back.
func (s *ExplorationStore) CountEvidenceForIntent(intentID int64) (findings, facts int, err error) {
	if intentID <= 0 {
		return 0, 0, nil
	}
	err = s.db.QueryRow(`SELECT count(*) FROM findings WHERE node_id = $1`, intentID).Scan(&findings)
	if err != nil {
		return 0, 0, err
	}
	err = s.db.QueryRow(`
SELECT count(*)
  FROM exploration_edges e
  JOIN exploration_nodes n ON n.id = e.dst_id
 WHERE e.src_id = $1
   AND e.rel IN ('yields','proves')
   AND n.kind IN ('fact','finding')`, intentID).Scan(&facts)
	return findings, facts, err
}

// FirstFindingRef returns an evidence pointer for a finding the intent produced.
func (s *ExplorationStore) FirstFindingRef(intentID int64) (string, error) {
	if intentID <= 0 {
		return "", nil
	}
	var id int64
	err := s.db.QueryRow(`SELECT id FROM findings WHERE node_id = $1 ORDER BY id LIMIT 1`, intentID).Scan(&id)
	if err == sql.ErrNoRows {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return "finding:" + itoa(id), nil
}

// Context variants used by the engine when the task handle is not bound to an
// exploration store (kept for symmetry with the rest of the db package).
func (d *DB) ResolveHypothesisCtx(ctx context.Context, intentID int64, status, evidenceRef string) (bool, error) {
	if intentID <= 0 {
		return false, nil
	}
	res, err := d.ExecContext(ctx, `
UPDATE hypotheses SET status=$1, evidence_ref=$2, resolved_at=now()
 WHERE intent_id=$3 AND status='open'`, status, evidenceRef, intentID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}
