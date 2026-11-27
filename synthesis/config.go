// Package synthesis implements the payload synthesis worker (3B): a mutation
// loop that grows payloads against a target endpoint, scores every response
// against a measured baseline, and stops at the first variant that bypasses
// the blocking signature.
package synthesis

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

// Thresholds are the response-oracle knobs (3B.3). Every one of them is
// configurable through the synthesis config file; the defaults below are the
// values used when no file is present.
type Thresholds struct {
	// StatusDeltaMin is the smallest |status - baseline status| that counts as
	// a behavioural change.
	StatusDeltaMin int `json:"status_delta_min"`
	// LengthDeltaRatio is |len - base| / base that counts as a length change.
	LengthDeltaRatio float64 `json:"length_delta_ratio"`
	// ReflectionMinRatio is the fraction of the payload that must be echoed
	// back for the response to count as reflecting the payload.
	ReflectionMinRatio float64 `json:"reflection_min_ratio"`
	// TimingDeltaMs is how many milliseconds slower than baseline counts as a
	// timing change.
	TimingDeltaMs float64 `json:"timing_delta_ms"`
	// SurvivorRatio is the fraction of the best-scoring variants kept as the
	// next round's seed (0 < r <= 1).
	SurvivorRatio float64 `json:"survivor_ratio"`
	// VariantsPerSeed is how many mutations each seed produces per round.
	VariantsPerSeed int `json:"variants_per_seed"`
	// TimeoutMs bounds a single HTTP exchange.
	TimeoutMs int `json:"timeout_ms"`
	// BaselineSamples is how many probes are averaged to fix the baseline.
	BaselineSamples int `json:"baseline_samples"`
}

// Config is the whole synthesis configuration file.
type Config struct {
	Thresholds Thresholds `json:"thresholds"`
	// BypassStatuses are status codes treated as a bypass outright (a WAF
	// answering 500 to a payload it used to block, or a 200 with the block
	// page gone). Empty means "no status is a bypass by itself".
	BypassStatuses []int `json:"bypass_statuses"`
	// BlockStatuses are the statuses the blocking signature produces. A
	// response that stops matching them is the primary bypass signal.
	BlockStatuses []int `json:"block_statuses"`
	// BlockSignature is a substr that marks a blocked response (a WAF page
	// marker, an error template). Case-folded before comparison.
	BlockSignature string `json:"block_signature"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Thresholds: Thresholds{
			StatusDeltaMin:     1,
			LengthDeltaRatio:   0.15,
			ReflectionMinRatio: 0.60,
			TimingDeltaMs:      400,
			SurvivorRatio:      0.34,
			VariantsPerSeed:    6,
			TimeoutMs:          15000,
			BaselineSamples:    3,
		},
		BlockStatuses: []int{403, 406, 419, 429, 503},
	}
}

// ConfigPath resolves the config file: MGEAR_SYNTHESIS_CONFIG when set,
// otherwise synthesis.json beside the binary. Returns "" when neither exists.
func ConfigPath() string {
	if p := os.Getenv("MGEAR_SYNTHESIS_CONFIG"); p != "" {
		return p
	}
	return ""
}

var (
	cfgMu      sync.RWMutex
	cfgCache   Config
	cfgLoaded  bool
	cfgFileStr string
)

// Load returns the process-wide configuration, reading the config file on the
// first call. A missing file is not an error: the defaults apply. A malformed
// file falls back to the defaults and is reported through the returned path so
// the caller can log it.
func Load() (Config, string, error) {
	cfgMu.RLock()
	if cfgLoaded {
		c, p := cfgCache, cfgFileStr
		cfgMu.RUnlock()
		return c, p, nil
	}
	cfgMu.RUnlock()

	path := ConfigPath()
	cfgMu.Lock()
	defer cfgMu.Unlock()
	if cfgLoaded {
		return cfgCache, cfgFileStr, nil
	}
	cfgCache = Default()
	cfgFileStr = path
	if path == "" {
		cfgLoaded = true
		return cfgCache, "", nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			cfgLoaded = true
			return cfgCache, path, err
		}
		cfgLoaded = true
		return cfgCache, path, nil
	}
	var parsed Config
	if err := json.Unmarshal(raw, &parsed); err != nil {
		cfgLoaded = true
		return cfgCache, path, err
	}
	// Merge: anything the file leaves at the zero value keeps its default.
	d := Default()
	if parsed.Thresholds.StatusDeltaMin == 0 {
		parsed.Thresholds.StatusDeltaMin = d.Thresholds.StatusDeltaMin
	}
	if parsed.Thresholds.LengthDeltaRatio == 0 {
		parsed.Thresholds.LengthDeltaRatio = d.Thresholds.LengthDeltaRatio
	}
	if parsed.Thresholds.ReflectionMinRatio == 0 {
		parsed.Thresholds.ReflectionMinRatio = d.Thresholds.ReflectionMinRatio
	}
	if parsed.Thresholds.TimingDeltaMs == 0 {
		parsed.Thresholds.TimingDeltaMs = d.Thresholds.TimingDeltaMs
	}
	if parsed.Thresholds.SurvivorRatio == 0 {
		parsed.Thresholds.SurvivorRatio = d.Thresholds.SurvivorRatio
	}
	if parsed.Thresholds.VariantsPerSeed == 0 {
		parsed.Thresholds.VariantsPerSeed = d.Thresholds.VariantsPerSeed
	}
	if parsed.Thresholds.TimeoutMs == 0 {
		parsed.Thresholds.TimeoutMs = d.Thresholds.TimeoutMs
	}
	if parsed.Thresholds.BaselineSamples == 0 {
		parsed.Thresholds.BaselineSamples = d.Thresholds.BaselineSamples
	}
	if parsed.BlockSignature == "" {
		parsed.BlockSignature = d.BlockSignature
	}
	if len(parsed.BlockStatuses) == 0 {
		parsed.BlockStatuses = d.BlockStatuses
	}
	cfgCache = parsed
	cfgLoaded = true
	return cfgCache, path, nil
}

// Reset clears the cached configuration (tests).
func Reset() {
	cfgMu.Lock()
	cfgLoaded = false
	cfgCache = Config{}
	cfgFileStr = ""
	cfgMu.Unlock()
}

// ExamplePath is where a sample config file is shipped.
func ExamplePath(base string) string { return filepath.Join(base, "synthesis.json") }
