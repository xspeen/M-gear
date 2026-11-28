package server

import (
	"log"
	"net/url"
	"regexp"
	"strings"

	"github.com/xspeen/m-gear/config"
)

// Auto-synthesis (3G): when a worker confirms a finding whose evidence names
// an endpoint with an injectable parameter, and MGEAR_AUTOSYNTH is on, the
// platform enqueues a synthesis intent against that endpoint right away — the
// mutation loop (3B) picks it up through the normal claim path, inside the
// task's existing scope, with the target gate applied to every request.

// autoSynthURL finds the first http(s) URL in free text (a finding summary,
// its PoC evidence, or the JSON of either).
var autoSynthURL = regexp.MustCompile(`https?://[^\s"'<>)\]},;]+`)

// autoSynthParam finds an explicit parameter mention ("param id", parameter=q,
// param: "user") in free text.
var autoSynthParam = regexp.MustCompile(`(?i)\bparam(?:eter)?\b\s*["']?[:=]?\s*["']?([A-Za-z0-9_.-]+)`)

// autoSynthTarget reads a target endpoint and an injectable parameter out of
// finding text. The URL's own first query parameter wins when it has one;
// otherwise an explicit parameter mention in the text is used; otherwise there
// is nothing to mutate and ok is false.
func autoSynthTarget(text string) (target, param string, ok bool) {
	m := autoSynthURL.FindString(text)
	if m == "" {
		return "", "", false
	}
	// Trim punctuation the regex lets through at the end of a sentence.
	target = strings.TrimRight(m, ".,;:!?")
	u, err := url.Parse(target)
	if err != nil || u.Host == "" {
		return "", "", false
	}
	if keys := u.Query(); len(keys) > 0 {
		// Deterministic pick: the alphabetically first parameter of the URL.
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		for i := 0; i < len(names); i++ {
			for j := i + 1; j < len(names); j++ {
				if names[j] < names[i] {
					names[i], names[j] = names[j], names[i]
				}
			}
		}
		param = names[0]
	}
	if param == "" {
		if pm := autoSynthParam.FindStringSubmatch(text); pm != nil {
			candidate := strings.Trim(pm[1], ".,;:!?")
			if candidate != "" && !strings.EqualFold(candidate, target) {
				param = candidate
			}
		}
	}
	if param == "" {
		return "", "", false
	}
	return target, param, true
}

// maybeAutoSynth is the engine hook, called from Task.NotifyFinding once a
// finding is recorded. It is a no-op unless MGEAR_AUTOSYNTH is on; every
// failure path logs and returns without touching the task, because an
// auto-enqueued extra intent must never break the finding notification itself.
func (t *Task) maybeAutoSynth(intentID int64, findingText string) {
	if !config.AutoSynth() || t.Store == nil {
		return
	}
	taskID, err := parseTaskID(t.ID)
	if err != nil || taskID <= 0 {
		return
	}

	// Prefer the persisted finding node: its payload carries the PoC evidence,
	// which usually names the endpoint more precisely than the summary.
	text := findingText
	if payload, ok, perr := t.Store.LatestFindingForIntent(intentID); perr == nil && ok {
		text = payload + "\n" + findingText
	}

	target, param, ok := autoSynthTarget(text)
	if !ok {
		return // no endpoint or nothing injectable — nothing for the loop to do
	}
	busy, berr := t.Store.HasOpenSynthesisIntent(target)
	if berr != nil {
		log.Printf("[autosynth] task %s: dedupe check failed for %s: %v", t.ID, target, berr)
		return
	}
	if busy {
		return // a loop against this endpoint is already queued or running
	}

	budget := config.AutoSynthBudget()
	payload := map[string]any{
		"summary":     "Auto-synthesis: mutate parameter " + param + " of " + target,
		"worker_type": "synthesis",
		"target":      target,
		"param":       param,
		"budget":      budget,
		// Empty seed/baseline/method: the loop starts from a blank probe and
		// the sender defaults to GET, exactly as a hand-written intent with
		// only target/param/budget would.
	}
	// Priority 6: just above the planner's default (5) so the opportunity is
	// claimed promptly, but below the operator injection channel (9).
	id, err := t.Store.AddIntent(payload, 6, nil, "autosynth")
	if err != nil {
		log.Printf("[autosynth] task %s: enqueue failed for %s: %v", t.ID, target, err)
		return
	}
	// Join the hypothesis DAG like any other dispatched claim, so the loop's
	// outcome is scored against a prediction instead of floating free.
	statement := "Auto-synthesis can mutate parameter " + param + " of " + target +
		" into a response that differs from the measured baseline"
	predicted := "Success looks like: a payload variant whose response deltas " +
		"cross the oracle thresholds and stop matching the blocking signature"
	if _, herr := t.Store.AddHypothesis(taskID, id, statement, predicted); herr != nil {
		log.Printf("[autosynth] task %s: hypothesis write failed for intent %d: %v", t.ID, id, herr)
	}

	log.Printf("[autosynth] task %s: finding on %s queued synthesis intent #%d (param %q, budget %d)",
		t.ID, target, id, param, budget)
}
