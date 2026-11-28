package db

import (
	"database/sql"
	"errors"
)

// HasOpenSynthesisIntent reports whether this exploration already has a
// synthesis intent for target sitting in 'open' or 'running'. Auto-synthesis
// (3G) consults it before enqueueing so a burst of findings on one endpoint
// produces one mutation loop, not one per finding.
func (s *ExplorationStore) HasOpenSynthesisIntent(target string) (bool, error) {
	if target == "" {
		return false, nil
	}
	var exists bool
	err := s.db.QueryRow(`SELECT EXISTS(
SELECT 1 FROM exploration_nodes
WHERE exploration_id=$1 AND kind='intent'
  AND state IN ('open','running')
  AND payload->>'worker_type'='synthesis'
  AND payload->>'target'=$2)`, s.expID, target).Scan(&exists)
	return exists, err
}

// LatestFindingForIntent returns the payload of the newest finding node the
// given intent yielded, for the auto-synthesis hook to read an endpoint out
// of. ok is false when the intent yielded no finding (or is unknown).
func (s *ExplorationStore) LatestFindingForIntent(intentID int64) (string, bool, error) {
	if intentID <= 0 {
		return "", false, nil
	}
	var payload string
	err := s.db.QueryRow(`
SELECT n.payload FROM exploration_edges e
JOIN exploration_nodes n ON n.id = e.dst_id
WHERE e.exploration_id=$1 AND e.src_id=$2 AND e.rel=$3 AND n.kind='finding'
ORDER BY n.id DESC LIMIT 1`, s.expID, intentID, RelYields).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return payload, true, nil
}
