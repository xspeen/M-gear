package config

import (
	"os"
	"strings"
)

// AggressiveMode reports whether the operator turned on aggressive mode (3D).
//
// It is read from the environment on every call so a restart is not needed to
// flip it: MGEAR_AGGRESSIVE_MODE wins, AGGRESSIVE_MODE is the fallback, and an
// unset or unparsable value is false. Aggressive mode raises the worker's
// urgency — it never widens the target scope; scope enforcement and the kill
// switch stay in force either way (3D.2, 3D.3).
func AggressiveMode() bool {
	if v, ok := os.LookupEnv("MGEAR_AGGRESSIVE_MODE"); ok {
		return truthy(v)
	}
	return truthy(os.Getenv("AGGRESSIVE_MODE"))
}

// truthy parses the usual affirmative spellings. Anything else is false, so a
// typo can only ever make the tool quieter, never louder.
func truthy(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
