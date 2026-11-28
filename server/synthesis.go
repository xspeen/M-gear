package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/Autumn-27/norma/harness"
	"github.com/xspeen/m-gear/agent"
	"github.com/xspeen/m-gear/db"
	"github.com/xspeen/m-gear/synthesis"
)

// synthesisPayload is the intent payload shape the synthesis worker type reads
// (3B.1): target endpoint, parameter, blocking signature and intent budget.
type synthesisPayload struct {
	WorkerType        string            `json:"worker_type"`
	Target            string            `json:"target"`
	Param             string            `json:"param"`
	BlockingSignature string            `json:"blocking_signature"`
	Budget            int               `json:"budget"`
	Method            string            `json:"method"`
	Seed              string            `json:"seed"`
	Baseline          string            `json:"baseline"`
	Headers           map[string]string `json:"headers"`
}

// synthesisRequest reports whether an intent dispatches the synthesis worker
// type, and with what request.
func synthesisRequest(intent *db.Node) (synthesis.Request, bool) {
	if intent == nil || len(intent.Payload) == 0 {
		return synthesis.Request{}, false
	}
	var p synthesisPayload
	if err := json.Unmarshal(intent.Payload, &p); err != nil {
		return synthesis.Request{}, false
	}
	if !strings.EqualFold(strings.TrimSpace(p.WorkerType), "synthesis") {
		return synthesis.Request{}, false
	}
	return synthesis.Request{
		Target:            strings.TrimSpace(p.Target),
		Param:             strings.TrimSpace(p.Param),
		BlockingSignature: p.BlockingSignature,
		Budget:            p.Budget,
		Method:            p.Method,
		Seed:              p.Seed,
		Baseline:          p.Baseline,
		Headers:           p.Headers,
		IntentID:          intent.ID,
	}, true
}

// runSynthesis executes the mutation loop for one claimed synthesis intent and
// reports the terminal reason and write counts the rest of the engine expects.
// A bypass records a finding carrying the winning payload as evidence.
func (e *Engine) runSynthesis(ctx context.Context, t *Task, name string, req synthesis.Request, intent *db.Node, emit func(db.Activity)) (harness.TerminalReason, agent.WriteCounts, error) {
	var wrote agent.WriteCounts
	taskID, _ := strconv.ParseInt(t.ID, 10, 64)
	req.TaskID = taskID
	req.IntentID = intent.ID
	if err := req.Validate(); err != nil {
		return "", wrote, err
	}

	cfg, cfgPath, cfgErr := synthesis.Load()
	if cfgErr != nil {
		log.Printf("[worker %s] synthesis intent #%d: config %s unreadable, using defaults: %v", name, intent.ID, cfgPath, cfgErr)
	}

	iid := intent.ID
	logf := func(msg string) {
		log.Printf("[worker %s] synthesis intent #%d: %s", name, intent.ID, msg)
		if emit != nil {
			emit(db.Activity{NodeID: &iid, Worker: name, Kind: "text", Summary: msg})
		}
	}
	logf(fmt.Sprintf("start target=%s param=%s budget=%d", req.Target, req.Param, req.Budget))

	sender := synthesis.NewHTTPSender(time.Duration(cfg.Thresholds.TimeoutMs) * time.Millisecond)
	res, err := synthesis.Run(ctx, req, sender, cfg, logf)
	if err != nil {
		// 3D.2 — a refused target is a fact, not a crash: log the worker-level
		// scope refusal loudly and let the intent finish with the refusal as
		// its outcome.
		if errors.Is(err, synthesis.ErrOutOfScope) {
			logScopeRefusal(name, "synthesis", req.Target, err.Error())
			logf("scope refusal: " + err.Error())
		}
		return "", wrote, err
	}
	if !res.Bypass {
		logf(fmt.Sprintf("no bypass after %d rounds (%d requests)", res.Rounds, res.Sent))
		return harness.ReasonCompleted, wrote, nil
	}

	summary := fmt.Sprintf("Synthesis bypass on parameter %q of %s", req.Param, req.Target)
	evidence := fmt.Sprintf("payload: %s\noracle: %s\nrounds: %d, requests: %d",
		res.Payload, res.Evidence, res.Rounds, res.Sent)
	if _, ferr := t.Store.AddStandaloneFinding(taskID, intent.ID,
		"injection", summary, "high", summary, evidence, name, nil); ferr != nil {
		return harness.ReasonCompleted, wrote, fmt.Errorf("record synthesis finding: %w", ferr)
	}
	wrote.Findings = 1
	logf(fmt.Sprintf("bypass recorded as finding with payload %q", res.Payload))
	return harness.ReasonCompleted, wrote, nil
}
