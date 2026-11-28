package intercept

import (
	"errors"
	"strings"
	"sync/atomic"
	"time"
)

var (
	errQuarantineHost = errors.New("quarantine requires a host")
	errQuarantineTTL  = errors.New("quarantine requires a positive ttl")
)

// TargetQuarantined is the block code for a host the operator put on the
// no-go list directly (3E.1). It is not a scope rule and not an approval
// decision: an operator places it, it expires on its own, and no approval can
// clear it — only the operator can.
const TargetQuarantined = "TARGET_QUARANTINED"

// QuarantineEntry is one no-go host. Host is a lower-case name; a leading
// "*." matches the name and every subdomain of it.
type QuarantineEntry struct {
	Host      string    `json:"host"`
	Reason    string    `json:"reason"`
	Until     time.Time `json:"until"`
	CreatedAt time.Time `json:"created_at"`
}

// quarantine holds the active entries as an immutable slice: readers load a
// snapshot and walk it, writers replace it wholesale, so the hot gate path
// never takes a lock.
var quarantine atomic.Value // []QuarantineEntry

func init() { quarantine.Store([]QuarantineEntry(nil)) }

// LoadQuarantine installs the persisted entries at startup, dropping the ones
// that already expired.
func LoadQuarantine(entries []QuarantineEntry) {
	now := time.Now().UTC()
	kept := make([]QuarantineEntry, 0, len(entries))
	for _, e := range entries {
		if e.Host == "" || (!e.Until.IsZero() && !e.Until.After(now)) {
			continue
		}
		e.Host = strings.ToLower(strings.TrimSpace(e.Host))
		kept = append(kept, e)
	}
	quarantine.Store(kept)
}

// ListQuarantine returns the active entries, newest first. Expired rows are
// dropped from the stored list as they are seen.
func ListQuarantine() []QuarantineEntry {
	now := time.Now().UTC()
	cur, _ := quarantine.Load().([]QuarantineEntry)
	out := make([]QuarantineEntry, 0, len(cur))
	alive := make([]QuarantineEntry, 0, len(cur))
	for _, e := range cur {
		if !e.Until.IsZero() && !e.Until.After(now) {
			continue
		}
		out = append(out, e)
		alive = append(alive, e)
	}
	if len(alive) != len(cur) {
		quarantine.Store(alive)
	}
	return out
}

// AddQuarantine places a host on the no-go list for ttl. A non-positive ttl is
// refused: a quarantine that never expires is a scope change, not a brake.
func AddQuarantine(host, reason string, ttl time.Duration) (QuarantineEntry, error) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return QuarantineEntry{}, errQuarantineHost
	}
	if ttl <= 0 {
		return QuarantineEntry{}, errQuarantineTTL
	}
	now := time.Now().UTC()
	entry := QuarantineEntry{
		Host:      host,
		Reason:    strings.TrimSpace(reason),
		Until:     now.Add(ttl),
		CreatedAt: now,
	}
	cur, _ := quarantine.Load().([]QuarantineEntry)
	next := make([]QuarantineEntry, 0, len(cur)+1)
	next = append(next, entry)
	for _, e := range cur {
		if e.Host != host && (e.Until.IsZero() || e.Until.After(now)) {
			next = append(next, e)
		}
	}
	quarantine.Store(next)
	return entry, nil
}

// RemoveQuarantine takes a host off the list. It reports whether a row was
// there.
func RemoveQuarantine(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	cur, _ := quarantine.Load().([]QuarantineEntry)
	next := make([]QuarantineEntry, 0, len(cur))
	removed := false
	for _, e := range cur {
		if e.Host == host {
			removed = true
			continue
		}
		next = append(next, e)
	}
	if removed {
		quarantine.Store(next)
	}
	return removed
}

// QuarantineHit reports whether host is quarantined and returns the operator's
// reason. It is called on every gated target, so it only walks an immutable
// snapshot and never allocates on a miss.
func QuarantineHit(host string) (string, bool) {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return "", false
	}
	cur, _ := quarantine.Load().([]QuarantineEntry)
	if len(cur) == 0 {
		return "", false
	}
	now := time.Now().UTC()
	for _, e := range cur {
		if !e.Until.IsZero() && !e.Until.After(now) {
			continue
		}
		if quarantineMatches(e.Host, host) {
			if e.Reason != "" {
				return e.Reason, true
			}
			return "this host is quarantined by the operator", true
		}
	}
	return "", false
}

// quarantineMatches pairs an exact host, or a "*.suffix" pattern with the name
// and every subdomain of it.
func quarantineMatches(pattern, host string) bool {
	if pattern == host {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := pattern[1:] // ".example.com"
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return false
}
