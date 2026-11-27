package synthesis

import (
	"math/rand"
	"strings"
)

// Mutators are the payload transformations the loop applies to a seed. Each one
// is a small, well-known evasion move; the loop picks a deterministic subset
// per round so a run is reproducible from (seed, round).
var mutators = []struct {
	name string
	fn   func(string) string
}{
	{"quote_close", func(s string) string { return s + `"` }},
	{"quote_close_comment", func(s string) string { return s + `-- "` }},
	{"backslash_escape", func(s string) string { return strings.ReplaceAll(s, `'`, `\'`) }},
	{"comment_terminator", func(s string) string { return s + "/*" }},
	{"nested_comment", func(s string) string { return strings.ReplaceAll(s, "/*", "/**/") }},
	{"double_url_encode", func(s string) string { return strings.ReplaceAll(s, "%", "%25") }},
	{"unicode_normalize", func(s string) string {
		return strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return r - 32 // fold case without touching the rest
			}
			return r
		}, s)
	}},
	{"inline_comment", func(s string) string { return strings.ReplaceAll(s, " ", "/**/ ") }},
	{"null_pad", func(s string) string { return s + "%00" }},
	{"newline_split", func(s string) string { return strings.ReplaceAll(s, " ", "%0a") }},
	{"tab_split", func(s string) string { return strings.ReplaceAll(s, " ", "%09") }},
	{"chunk_pad", func(s string) string { return s + strings.Repeat("A", 32) }},
	{"json_escape", func(s string) string { return strings.ReplaceAll(s, `"`, `\"`) }},
	{"paren_wrap", func(s string) string { return "(" + s + ")" }},
}

// Mutate returns up to n variants of seed for round i. The selection is seeded
// by (seed, round) so the same call always yields the same variants — the loop
// is reproducible and a later round never repeats an earlier one.
func Mutate(seed string, i, n int) []string {
	if n <= 0 {
		return nil
	}
	if seed == "" {
		seed = "'"
	}
	r := rand.New(rand.NewSource(int64(i)*1_000_003 + int64(len(seed))*31 + 7))
	// Deterministic shuffle of the mutator table for this round.
	order := make([]int, len(mutators))
	for k := range order {
		order[k] = k
	}
	r.Shuffle(len(order), func(a, b int) { order[a], order[b] = order[b], order[a] })

	seen := map[string]bool{seed: true}
	out := make([]string, 0, n)
	for _, idx := range order {
		if len(out) >= n {
			break
		}
		v := mutators[idx].fn(seed)
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	// Pairwise combinations when the single mutators run out: two moves applied
	// together are what actually slips past a signature.
	for a := 0; len(out) < n && a < len(mutators); a++ {
		for b := a + 1; len(out) < n && b < len(mutators); b++ {
			v := mutators[b].fn(mutators[a].fn(seed))
			if v == "" || seen[v] {
				continue
			}
			seen[v] = true
			out = append(out, v)
		}
	}
	return out
}

// Rank orders candidates by how much they moved the oracle: a bypass first,
// then by how many signals changed.
func rankOf(s Score) int {
	if s.Bypass {
		return 1 << 30
	}
	n := 0
	if s.StatusDelta > 0 {
		n++
	}
	if s.LengthDelta > 0 {
		n++
	}
	if s.Reflected {
		n++
	}
	if s.TimingDeltaMs != 0 {
		n++
	}
	return n
}
