package config

import (
	"os"
	"testing"
)

func TestAutoSynthDefaultOff(t *testing.T) {
	t.Setenv("MGEAR_AUTOSYNTH", "")
	t.Setenv("AUTOSYNTH", "")
	// Present-but-empty must stay off and must not resurrect a stale fallback.
	if AutoSynth() {
		t.Fatal("AutoSynth() = true with both variables empty")
	}
}

func TestAutoSynthReadsMGEARFirst(t *testing.T) {
	t.Setenv("AUTOSYNTH", "1")
	t.Setenv("MGEAR_AUTOSYNTH", "false")
	if AutoSynth() {
		t.Fatal("MGEAR_AUTOSYNTH=false lost to AUTOSYNTH=1")
	}
	t.Setenv("MGEAR_AUTOSYNTH", "on")
	if !AutoSynth() {
		t.Fatal("MGEAR_AUTOSYNTH=on not honoured")
	}
}

func TestAutoSynthFallsBack(t *testing.T) {
	// Unset, not empty: only an absent MGEAR_ key reaches AUTOSYNTH.
	for _, k := range []string{"MGEAR_AUTOSYNTH", "AUTOSYNTH"} {
		if old, ok := os.LookupEnv(k); ok {
			t.Cleanup(func() { _ = os.Setenv(k, old) })
		} else {
			t.Cleanup(func() { _ = os.Unsetenv(k) })
		}
		_ = os.Unsetenv(k)
	}
	if err := os.Setenv("AUTOSYNTH", "yes"); err != nil {
		t.Fatal(err)
	}
	if !AutoSynth() {
		t.Fatal("AUTOSYNTH=yes not honoured when MGEAR_ is absent")
	}
}

func TestAutoSynthBudgetClamp(t *testing.T) {
	t.Setenv("MGEAR_AUTOSYNTH_BUDGET", "")
	t.Setenv("AUTOSYNTH_BUDGET", "")
	if got := AutoSynthBudget(); got != 12 {
		t.Errorf("default budget = %d, want 12", got)
	}
	for env, want := range map[string]int{"1": 1, "24": 24, "0": 1, "-5": 1, "999": 64, "abc": 12} {
		t.Setenv("MGEAR_AUTOSYNTH_BUDGET", env)
		if got := AutoSynthBudget(); got != want {
			t.Errorf("budget %q = %d, want %d", env, got, want)
		}
	}
	t.Setenv("MGEAR_AUTOSYNTH_BUDGET", "")
	t.Setenv("AUTOSYNTH_BUDGET", "7")
	// Present-but-empty MGEAR_ wins over the fallback by design (same rule as
	// AutoSynth itself): only an absent key reaches AUTOSYNTH_BUDGET.
	if got := AutoSynthBudget(); got != 12 {
		t.Errorf("empty MGEAR_ budget = %d, want 12 (fallback must not resurrect)", got)
	}
	_ = os.Unsetenv("MGEAR_AUTOSYNTH_BUDGET")
	if got := AutoSynthBudget(); got != 7 {
		t.Errorf("fallback budget = %d, want 7", got)
	}
}
