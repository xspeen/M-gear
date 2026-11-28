package intercept

import (
	"testing"
	"time"
)

func TestQuarantineMatchAndExpiry(t *testing.T) {
	LoadQuarantine(nil)
	defer LoadQuarantine(nil)

	if _, hit := QuarantineHit("example.com"); hit {
		t.Fatal("empty quarantine must not hit")
	}

	if _, err := AddQuarantine("", "x", time.Hour); err == nil {
		t.Error("empty host must be refused")
	}
	if _, err := AddQuarantine("example.com", "x", 0); err == nil {
		t.Error("non-positive ttl must be refused")
	}

	e, err := AddQuarantine("*.evil.example", "operator: staging is live", 50*time.Millisecond)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if e.Host != "*.evil.example" {
		t.Errorf("host = %q", e.Host)
	}

	for _, h := range []string{"a.evil.example", "b.c.evil.example"} {
		if reason, hit := QuarantineHit(h); !hit || reason != "operator: staging is live" {
			t.Errorf("%s: hit=%v reason=%q", h, hit, reason)
		}
	}
	if _, hit := QuarantineHit("notevil.example"); hit {
		t.Error("suffix pattern must not match a sibling name")
	}
	if _, hit := QuarantineHit("example.com"); hit {
		t.Error("unlisted host must not hit")
	}

	// An exact entry coexists with the wildcard: both are active until removed.
	if _, err := AddQuarantine("a.evil.example", "", time.Minute); err != nil {
		t.Fatalf("add exact: %v", err)
	}
	if _, hit := QuarantineHit("a.evil.example"); !hit {
		t.Error("exact entry must hit")
	}
	if _, hit := QuarantineHit("b.c.evil.example"); !hit {
		t.Error("wildcard must still hit while it is listed")
	}

	if !RemoveQuarantine("*.evil.example") {
		t.Error("remove must be case-insensitive and report the row")
	}
	if _, hit := QuarantineHit("b.c.evil.example"); hit {
		t.Error("wildcard row removed, subdomain must pass")
	}
	if _, hit := QuarantineHit("a.evil.example"); !hit {
		t.Error("exact entry must survive the wildcard removal")
	}
	if !RemoveQuarantine("A.EVIL.example") {
		t.Error("remove must fold case")
	}
	if RemoveQuarantine("a.evil.example") {
		t.Error("second remove must report nothing")
	}
}

func TestQuarantineTTLExpiry(t *testing.T) {
	LoadQuarantine(nil)
	defer LoadQuarantine(nil)

	if _, err := AddQuarantine("gone.example", "brief", 20*time.Millisecond); err != nil {
		t.Fatalf("add: %v", err)
	}
	if _, hit := QuarantineHit("gone.example"); !hit {
		t.Fatal("entry must hit before it expires")
	}
	time.Sleep(40 * time.Millisecond)
	if _, hit := QuarantineHit("gone.example"); hit {
		t.Error("expired entry must stop hitting")
	}
	if got := ListQuarantine(); len(got) != 0 {
		t.Errorf("ListQuarantine = %d rows, want 0", len(got))
	}
}

func TestLoadQuarantineDropsExpired(t *testing.T) {
	now := time.Now().UTC()
	LoadQuarantine([]QuarantineEntry{
		{Host: "live.example", Until: now.Add(time.Hour)},
		{Host: "dead.example", Until: now.Add(-time.Minute)},
		{Host: "", Until: now.Add(time.Hour)},
	})
	defer LoadQuarantine(nil)

	got := ListQuarantine()
	if len(got) != 1 || got[0].Host != "live.example" {
		t.Fatalf("ListQuarantine = %+v, want only live.example", got)
	}
	if _, hit := QuarantineHit("dead.example"); hit {
		t.Error("expired row loaded from storage must not hit")
	}
}
