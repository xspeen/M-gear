package config

import (
	"os"
	"testing"
)

func TestAggressiveModeDefaultOff(t *testing.T) {
	t.Setenv("MGEAR_AGGRESSIVE_MODE", "")
	t.Setenv("AGGRESSIVE_MODE", "")
	// An empty MGEAR_ value is an explicit empty string: present but unparsable
	// must stay off, and the fallback must not resurrect a stale AGGRESSIVE_MODE.
	if AggressiveMode() {
		t.Fatal("AggressiveMode() = true with both variables empty")
	}
}

func TestAggressiveModeReadsMGEARFirst(t *testing.T) {
	t.Setenv("AGGRESSIVE_MODE", "1")
	t.Setenv("MGEAR_AGGRESSIVE_MODE", "false")
	if AggressiveMode() {
		t.Fatal("MGEAR_AGGRESSIVE_MODE=false lost to AGGRESSIVE_MODE=1")
	}
	t.Setenv("MGEAR_AGGRESSIVE_MODE", "on")
	if !AggressiveMode() {
		t.Fatal("MGEAR_AGGRESSIVE_MODE=on not honoured")
	}
}

func TestAggressiveModeFallsBack(t *testing.T) {
	// Unset, not empty: only an absent MGEAR_ key reaches AGGRESSIVE_MODE.
	for _, k := range []string{"MGEAR_AGGRESSIVE_MODE", "AGGRESSIVE_MODE"} {
		if old, ok := os.LookupEnv(k); ok {
			t.Cleanup(func() { _ = os.Setenv(k, old) })
		} else {
			t.Cleanup(func() { _ = os.Unsetenv(k) })
		}
		_ = os.Unsetenv(k)
	}
	if AggressiveMode() {
		t.Fatal("AggressiveMode() = true with both variables unset")
	}
	if err := os.Setenv("AGGRESSIVE_MODE", "yes"); err != nil {
		t.Fatal(err)
	}
	if !AggressiveMode() {
		t.Fatal("AGGRESSIVE_MODE=yes not honoured when MGEAR_ is absent")
	}
}

func TestTruthy(t *testing.T) {
	for _, v := range []string{"1", "true", "TRUE", " yes ", "on", "On"} {
		if !truthy(v) {
			t.Errorf("truthy(%q) = false, want true", v)
		}
	}
	for _, v := range []string{"", "0", "no", "off", "maybe", "2"} {
		if truthy(v) {
			t.Errorf("truthy(%q) = true, want false", v)
		}
	}
}
