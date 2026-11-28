package config

import (
	"os"
	"strconv"
)

// AutoSynth reports whether the operator turned on automatic payload
// synthesis (3G): when a worker confirms a finding that names an endpoint,
// the platform enqueues a synthesis intent against it instead of waiting for
// a later planning round to notice the opportunity.
//
// Read from the environment on every call, like AggressiveMode: MGEAR_AUTOSYNTH
// wins, AUTOSYNTH is the fallback, and an unset or unparsable value is off.
// Auto-synthesis only ever adds work inside the task's existing scope — the
// target gate and the kill switch apply to its requests like any other worker's.
func AutoSynth() bool {
	if v, ok := os.LookupEnv("MGEAR_AUTOSYNTH"); ok {
		return truthy(v)
	}
	return truthy(os.Getenv("AUTOSYNTH"))
}

// AutoSynthBudget is the mutation-loop budget of an auto-enqueued synthesis
// intent (MGEAR_AUTOSYNTH_BUDGET). Default 12, clamped to 1..64 so a typo can
// neither disable the feature nor turn it into an unbounded request storm.
func AutoSynthBudget() int {
	v, ok := os.LookupEnv("MGEAR_AUTOSYNTH_BUDGET")
	if !ok {
		v = os.Getenv("AUTOSYNTH_BUDGET")
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 12
	}
	if n < 1 {
		return 1
	}
	if n > 64 {
		return 64
	}
	return n
}
