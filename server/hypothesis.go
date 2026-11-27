package server

import (
	"fmt"
	"log"

	"github.com/xspeen/m-gear/agent"
	"github.com/xspeen/m-gear/db"
)

// resolveHypothesis writes a worker's verdict back onto the claim its intent
// carried (3A.3).
//
// A run that persisted facts or findings substantiated the prediction →
// confirmed, with the finding (or the intent trace) as the evidence pointer. A
// run that ended without substantiating it → falsified, so the planner's
// "Falsified hypotheses — do not repeat" memory grows and the same shape is
// never re-dispatched.
func (e *Engine) resolveHypothesis(t *Task, intent *db.Node, state string, wrote agent.WriteCounts) {
	if t == nil || t.Store == nil || intent == nil {
		return
	}
	findings, facts, err := t.Store.CountEvidenceForIntent(intent.ID)
	if err != nil {
		log.Printf("[hypothesis] intent %d evidence lookup failed: %v", intent.ID, err)
	}
	positive := wrote.Findings > 0 || wrote.Facts > 0 || findings > 0 || facts > 0
	status := db.HypFalsified
	if positive {
		status = db.HypConfirmed
	}
	ref := fmt.Sprintf("trace:intent/%d", intent.ID)
	if findings > 0 {
		if f, ferr := t.Store.FirstFindingRef(intent.ID); ferr == nil && f != "" {
			ref = f
		}
	}
	updated, werr := t.Store.ResolveHypothesis(intent.ID, status, ref)
	if werr != nil {
		log.Printf("[hypothesis] intent %d %s write-back failed: %v", intent.ID, status, werr)
		return
	}
	if updated {
		log.Printf("[hypothesis] task %s intent %d state=%s hypothesis=%s evidence=%s",
			t.ID, intent.ID, state, status, ref)
	}
}
