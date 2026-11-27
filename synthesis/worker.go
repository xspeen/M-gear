package synthesis

import (
	"context"
	"fmt"
	"time"
)

// Request is what a synthesis intent carries (3B.1): the target endpoint, the
// parameter being attacked, the blocking signature that marks a refused
// response, and the intent budget that bounds the loop.
type Request struct {
	Target            string `json:"target"`
	Param             string `json:"param"`
	BlockingSignature string `json:"blocking_signature"`
	Budget            int    `json:"budget"`
	Method            string `json:"method"`
	Seed              string `json:"seed"`
	// Baseline is the benign probe used to fix the reference response; it
	// defaults to Seed when empty.
	Baseline string `json:"baseline"`
	// Headers are extra request headers (cookie, auth) carried by the intent.
	Headers map[string]string `json:"headers,omitempty"`

	IntentID int64 `json:"intent_id"`
	TaskID   int64 `json:"task_id"`
}

// Sender performs exactly one exchange.
type Sender interface {
	Send(ctx context.Context, req Request, payload string) (Response, error)
}

// Result is the loop's verdict.
type Result struct {
	Bypass    bool     `json:"bypass"`
	Payload   string   `json:"payload,omitempty"`
	Score     Score    `json:"score"`
	Rounds    int      `json:"rounds"`
	Sent      int      `json:"sent"`
	Survivors int      `json:"survivors"`
	Evidence  string   `json:"evidence,omitempty"`
	Log       []string `json:"log,omitempty"`
}

// Validate checks the intent actually carries everything the loop needs.
func (r Request) Validate() error {
	if r.Target == "" {
		return fmt.Errorf("synthesis: target endpoint is required")
	}
	if r.Param == "" {
		return fmt.Errorf("synthesis: parameter is required")
	}
	if r.Budget <= 0 {
		return fmt.Errorf("synthesis: intent budget must be positive")
	}
	return nil
}

// Send is the convenience wrapper the engine uses so a nil Sender is an error
// rather than a panic.
func sendOnce(ctx context.Context, s Sender, req Request, payload string) (Response, error) {
	if s == nil {
		return Response{}, fmt.Errorf("synthesis: no sender")
	}
	return s.Send(ctx, req, payload)
}

// Run is the mutation loop (3B.2):
//
//	for i in 0..budget:
//	    variants = mutate(seed, i)
//	    for v in variants:
//	        resp   = send(target, v)
//	        score  = score_response(resp, baseline)
//	        if score.bypass: record the finding with v as evidence and return
//	        keep survivors above threshold
//	    seed = best survivors
//
// logf may be nil.
func Run(ctx context.Context, req Request, send Sender, cfg Config, logf func(string)) (Result, error) {
	if err := req.Validate(); err != nil {
		return Result{}, err
	}
	if req.BlockingSignature != "" {
		cfg.BlockSignature = req.BlockingSignature
	}
	th := cfg.Thresholds
	logln := func(format string, args ...any) {
		if logf != nil {
			logf(fmt.Sprintf(format, args...))
		}
	}

	basePayload := req.Baseline
	if basePayload == "" {
		basePayload = req.Seed
	}
	if basePayload == "" {
		basePayload = "" // a blank probe is a legitimate baseline
	}

	// Fix the baseline: the response the endpoint gives before any mutation.
	var base Baseline
	samples := th.BaselineSamples
	if samples < 1 {
		samples = 1
	}
	var statusSum, lenSum int
	var timingSum time.Duration
	var lastBody string
	got := 0
	for i := 0; i < samples && ctx.Err() == nil; i++ {
		resp, err := sendOnce(ctx, send, req, basePayload)
		if err != nil {
			logln("baseline probe %d failed: %v", i+1, err)
			continue
		}
		statusSum += resp.Status
		lenSum += resp.Length
		timingSum += resp.Timing
		lastBody = resp.Body
		got++
	}
	if got == 0 {
		return Result{}, fmt.Errorf("synthesis: baseline unreachable for %s", req.Target)
	}
	base = Baseline{
		Status: statusSum / got,
		Length: lenSum / got,
		Timing: timingSum / time.Duration(got),
		Body:   lastBody,
	}
	logln("baseline fixed: status=%d len=%d timing=%dms", base.Status, base.Length, base.Timing.Milliseconds())

	res := Result{}
	seed := req.Seed
	if seed == "" {
		seed = basePayload
	}
	survivors := make([]string, 0, th.VariantsPerSeed)

	for i := 0; i < req.Budget && ctx.Err() == nil; i++ {
		res.Rounds = i + 1
		variants := Mutate(seed, i, th.VariantsPerSeed)
		if len(variants) == 0 {
			logln("round %d: no new variants", i)
			break
		}
		type cand struct {
			payload string
			score   Score
		}
		round := make([]cand, 0, len(variants))
		for _, v := range variants {
			if ctx.Err() != nil {
				break
			}
			resp, err := sendOnce(ctx, send, req, v)
			if err != nil {
				logln("round %d: send failed: %v", i, err)
				continue
			}
			res.Sent++
			score := cfg.ScoreResponse(resp, base, v)
			if score.Bypass {
				res.Bypass = true
				res.Payload = v
				res.Score = score
				res.Evidence = fmt.Sprintf("status=%d len=%d reasons=%v", resp.Status, resp.Length, score.Reasons)
				logln("round %d: BYPASS with %q (%v)", i, v, score.Reasons)
				// 3B.4 — the winning variant goes to the shared context store,
				// tagged with the target and param, so any other worker can
				// reuse it.
				Shared().Put(Variant{
					Target: req.Target, Param: req.Param, Payload: v,
					Status: resp.Status, Bypass: true, Reasons: score.Reasons,
					IntentID: req.IntentID,
				})
				return res, nil
			}
			if score.Changed {
				round = append(round, cand{payload: v, score: score})
			}
		}
		// Keep the survivors above threshold, best first.
		for a := 0; a < len(round); a++ {
			for b := a + 1; b < len(round); b++ {
				if rankOf(round[b].score) > rankOf(round[a].score) {
					round[a], round[b] = round[b], round[a]
				}
			}
		}
		survivors = survivors[:0]
		maxSurv := th.VariantsPerSeed
		if maxSurv < 1 {
			maxSurv = 1
		}
		for k := 0; k < len(round) && k < maxSurv; k++ {
			survivors = append(survivors, round[k].payload)
		}
		res.Survivors = len(survivors)
		logln("round %d: %d sent, %d survivors", i, res.Sent, len(survivors))
		if len(survivors) == 0 {
			// Nothing moved: widen the search instead of stalling on the seed.
			seed = Mutate(seed, i+1000, 1)[0]
			continue
		}
		// seed = best survivors (the best first, so the next round extends it).
		seed = survivors[0]
	}
	logln("budget exhausted: sent=%d rounds=%d", res.Sent, res.Rounds)
	return res, nil
}
