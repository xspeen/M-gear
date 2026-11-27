package synthesis

import (
	"strings"
	"time"
)

// Response is one HTTP exchange as the oracle sees it.
type Response struct {
	Status int
	Length int
	Timing time.Duration
	Body   string
}

// Baseline is the reference exchange for a (target, param) pair: what the
// endpoint answers when nothing is mutated.
type Baseline struct {
	Status int
	Length int
	Timing time.Duration
	Body   string
}

// Score is score_response's verdict (3B.3). It measures the four signals the
// spec requires — status delta, response length delta, reflection of the
// payload, and timing delta against the baseline — and folds them into a
// bypass decision.
type Score struct {
	StatusDelta     int      `json:"status_delta"`
	LengthDelta     float64  `json:"length_delta"` // relative, |len-base|/base
	ReflectionRatio float64  `json:"reflection_ratio"`
	Reflected       bool     `json:"reflected"`
	TimingDeltaMs   float64  `json:"timing_delta_ms"`
	Changed         bool     `json:"changed"`
	Bypass          bool     `json:"bypass"`
	Reasons         []string `json:"reasons"`
}

func absf(v float64) float64 {
	if v < 0 {
		return -v
	}
	return v
}

func absi(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// reflectRatio is the fraction of the payload echoed back by the response.
// The payload is windowed into 4-character shingles and each shingle is looked
// up in the body, so an escaped or re-encoded payload still scores partially
// instead of all-or-nothing.
func reflectRatio(payload, body string) float64 {
	p := strings.ToLower(strings.TrimSpace(payload))
	b := strings.ToLower(body)
	if p == "" || b == "" {
		return 0
	}
	if strings.Contains(b, p) {
		return 1
	}
	const shingle = 4
	if len(p) <= shingle {
		if strings.Contains(b, p) {
			return 1
		}
		return 0
	}
	total, hits := 0, 0
	for i := 0; i+shingle <= len(p); i++ {
		total++
		if strings.Contains(b, p[i:i+shingle]) {
			hits++
		}
	}
	if total == 0 {
		return 0
	}
	return float64(hits) / float64(total)
}

// blocked reports whether an exchange looks like the WAF/block page: either a
// status the config treats as a block, or the blocking signature in the body.
func (c Config) blocked(status int, body string) bool {
	for _, s := range c.BlockStatuses {
		if status == s {
			return true
		}
	}
	if sig := strings.TrimSpace(c.BlockSignature); sig != "" {
		if strings.Contains(strings.ToLower(body), strings.ToLower(sig)) {
			return true
		}
	}
	return false
}

// BypassStatus reports a status the config treats as an outright bypass.
func (c Config) BypassStatus(status int) bool {
	for _, s := range c.BypassStatuses {
		if status == s {
			return true
		}
	}
	return false
}

// ScoreResponse measures resp against baseline and decides whether the payload
// bypassed the block. This is the function the mutation loop calls per variant.
func (c Config) ScoreResponse(resp Response, base Baseline, payload string) Score {
	th := c.Thresholds
	s := Score{}

	s.StatusDelta = absi(resp.Status - base.Status)
	if base.Length > 0 {
		s.LengthDelta = absf(float64(resp.Length-base.Length)) / float64(base.Length)
	}
	s.TimingDeltaMs = float64(resp.Timing-base.Timing) / float64(time.Millisecond)
	s.ReflectionRatio = reflectRatio(payload, resp.Body)
	baseReflected := reflectRatio(payload, base.Body) >= th.ReflectionMinRatio
	s.Reflected = s.ReflectionRatio >= th.ReflectionMinRatio

	if s.StatusDelta >= th.StatusDeltaMin {
		s.Changed = true
		s.Reasons = append(s.Reasons, "status_delta")
	}
	if s.LengthDelta >= th.LengthDeltaRatio {
		s.Changed = true
		s.Reasons = append(s.Reasons, "length_delta")
	}
	if s.TimingDeltaMs >= th.TimingDeltaMs {
		s.Changed = true
		s.Reasons = append(s.Reasons, "timing_delta")
	}
	if s.Reflected && !baseReflected {
		s.Changed = true
		s.Reasons = append(s.Reasons, "reflection")
	}

	baseBlocked := c.blocked(base.Status, base.Body)
	respBlocked := c.blocked(resp.Status, resp.Body)

	// The block disappearing is the primary bypass signal.
	if baseBlocked && !respBlocked {
		s.Bypass = true
		s.Reasons = append(s.Reasons, "block_cleared")
	}
	// An explicitly configured bypass status is a bypass on its own.
	if c.BypassStatus(resp.Status) && !c.BypassStatus(base.Status) {
		s.Bypass = true
		s.Reasons = append(s.Reasons, "bypass_status")
	}
	// The payload came back on a success status it never reached before.
	if s.Reflected && !baseReflected && resp.Status >= 200 && resp.Status < 400 && resp.Status != base.Status {
		s.Bypass = true
		s.Reasons = append(s.Reasons, "reflected_on_success")
	}
	return s
}
