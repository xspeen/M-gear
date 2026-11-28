package db

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
)

// ErrBadSteering is returned when a steering row would be meaningless: an
// empty directive or a non-positive round budget.
var ErrBadSteering = errors.New("steering requires a directive and a positive round budget")

// OperatorSteering is a directive the operator put in front of the planner: it
// is rendered into the planner's situational block for the next few rounds and
// then disappears on its own. It is not a task goal and not a worker
// injection — it steers the planning round itself.
type OperatorSteering struct {
	ID              int64      `json:"id"`
	TaskID          int64      `json:"task_id"` // 0 = every task
	Directive       string     `json:"directive"`
	RemainingRounds int        `json:"remaining_rounds"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       *time.Time `json:"expires_at,omitempty"`
}

const steeringCols = `id, COALESCE(task_id, 0), directive, remaining_rounds,
	created_at, expires_at`

func scanSteering(row interface{ Scan(...any) error }) (OperatorSteering, error) {
	var s OperatorSteering
	err := row.Scan(&s.ID, &s.TaskID, &s.Directive, &s.RemainingRounds,
		&s.CreatedAt, &s.ExpiresAt)
	return s, err
}

// AddSteering writes one directive. taskID 0 means "every task". A positive
// ttl sets an independent expiry on top of the round budget.
func (s *ExplorationStore) AddSteering(taskID int64, directive string, rounds int, ttl time.Duration) (OperatorSteering, error) {
	directive = strings.TrimSpace(directive)
	if directive == "" || rounds <= 0 {
		return OperatorSteering{}, ErrBadSteering
	}
	var expires *time.Time
	if ttl > 0 {
		t := time.Now().UTC().Add(ttl)
		expires = &t
	}
	var tid sql.NullInt64
	if taskID > 0 {
		tid = sql.NullInt64{Int64: taskID, Valid: true}
	}
	var id int64
	err := s.db.QueryRow(`
INSERT INTO operator_steering(task_id, directive, remaining_rounds, expires_at)
VALUES ($1, $2, $3, $4) RETURNING id`,
		tid, directive, rounds, expires).Scan(&id)
	if err != nil {
		return OperatorSteering{}, err
	}
	return OperatorSteering{
		ID: id, TaskID: taskID, Directive: directive,
		RemainingRounds: rounds, CreatedAt: time.Now().UTC(), ExpiresAt: expires,
	}, nil
}

// ActiveSteering returns the directives that still apply to taskID: rows for
// this task plus global rows, unexpired, newest first. Expired rows are
// deleted as they are seen, so the table does not accumulate dead notes.
func (s *ExplorationStore) ActiveSteering(taskID int64) ([]OperatorSteering, error) {
	if _, err := s.db.Exec(`
DELETE FROM operator_steering
WHERE expires_at IS NOT NULL AND expires_at <= now()`); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`
SELECT `+steeringCols+` FROM operator_steering
WHERE (task_id IS NULL OR task_id = $1)
  AND (expires_at IS NULL OR expires_at > now())
ORDER BY id DESC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OperatorSteering
	for rows.Next() {
		st, err := scanSteering(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// ConsumeSteeringRound decrements the round budget of every directive that
// applied to taskID and deletes the ones that ran out. Called once per
// planning round that rendered them, so a directive cannot outlive its budget.
func (s *ExplorationStore) ConsumeSteeringRound(taskID int64) {
	ctx := context.Background()
	if _, err := s.db.ExecContext(ctx, `
UPDATE operator_steering
SET remaining_rounds = remaining_rounds - 1
WHERE (task_id IS NULL OR task_id = $1)
  AND (expires_at IS NULL OR expires_at > now())
  AND remaining_rounds > 0`, taskID); err != nil {
		return
	}
	_, _ = s.db.ExecContext(ctx, `DELETE FROM operator_steering WHERE remaining_rounds <= 0`)
}

// ClearSteering drops directives: by id when id > 0, otherwise every row for
// taskID (or every row at all when taskID is 0). Returns how many went.
func (s *ExplorationStore) ClearSteering(taskID, id int64) (int64, error) {
	var res interface {
		RowsAffected() (int64, error)
	}
	var err error
	switch {
	case id > 0:
		res, err = s.db.Exec(`DELETE FROM operator_steering WHERE id = $1`, id)
	case taskID > 0:
		res, err = s.db.Exec(`DELETE FROM operator_steering WHERE task_id = $1`, taskID)
	default:
		res, err = s.db.Exec(`DELETE FROM operator_steering`)
	}
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
