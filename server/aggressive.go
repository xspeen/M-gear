package server

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xspeen/m-gear/config"
)

// logScopeRefusal records a worker-level scope refusal (3D.2). Every refusal
// the intercept gate decides is already a row in the decision log; this line
// is the operator-facing trail that ties the refusal back to the worker that
// hit it, and it is emitted regardless of mode — scope enforcement never
// switches off.
func logScopeRefusal(worker, tool, target, reason string) {
	log.Printf("[scope] REFUSED worker=%s tool=%s target=%q reason=%s", worker, tool, target, reason)
}

// teardownLogDir is where the kill switch writes its teardown record (3D.3).
// The path is relative to the executable's directory, so a distributed binary
// keeps the record next to itself like every other runtime artifact.
func teardownLogDir() string {
	return filepath.Join(config.BaseDir(), "logs")
}

// writeTeardownLog persists what the kill switch did, so a halt leaves an
// audit trail on disk even when the database or the sessions it just revoked
// are gone. It returns the path written, or "" plus the error.
func writeTeardownLog(reason string, lines []string) (string, error) {
	dir := teardownLogDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	name := fmt.Sprintf("teardown-%s.log", time.Now().UTC().Format("20060102-150405"))
	path := filepath.Join(dir, name)

	var b strings.Builder
	fmt.Fprintf(&b, "M-gear kill switch teardown\n")
	fmt.Fprintf(&b, "at: %s\n", time.Now().UTC().Format(time.RFC3339))
	fmt.Fprintf(&b, "aggressive_mode: %v\n", config.AggressiveMode())
	fmt.Fprintf(&b, "reason: %s\n", strings.TrimSpace(reason))
	for _, l := range lines {
		fmt.Fprintf(&b, "%s\n", l)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o640); err != nil {
		return "", err
	}
	return path, nil
}
