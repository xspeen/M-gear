package synthesis

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// blockingServer answers 403 + a WAF signature for any payload containing the
// exact lowercase token "select". Case folding, comment insertion and the other
// evasions slip past it — which is what the loop has to discover.
func blockingServer(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Query().Get("q")
		if strings.Contains(p, "select") {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("waf blocked: " + p))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok, echoed=" + p))
	}))
}

func testConfig() Config {
	c := Default()
	c.BlockSignature = "waf blocked"
	c.Thresholds.VariantsPerSeed = 14 // try every mutator in the first round
	c.Thresholds.BaselineSamples = 1
	return c
}

func TestRunFindsBypass(t *testing.T) {
	srv := blockingServer(t)
	defer srv.Close()

	Reset()
	req := Request{
		Target:            srv.URL,
		Param:             "q",
		BlockingSignature: "waf blocked",
		Budget:            4,
		Seed:              "select password",
		Baseline:          "select password", // the unmutated probe is blocked
		IntentID:          42,
	}

	var logs []string
	res, err := Run(context.Background(), req, NewHTTPSender(5*time.Second), testConfig(),
		func(m string) { logs = append(logs, m) })
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.Bypass {
		t.Fatalf("expected a bypass, got none after %d rounds (%d sent); logs:\n%s",
			res.Rounds, res.Sent, strings.Join(logs, "\n"))
	}
	if res.Payload == "" {
		t.Fatal("bypass reported without a payload")
	}
	if strings.Contains(strings.ToLower(res.Payload), "select") &&
		!strings.Contains(res.Payload, "SELECT") && !strings.Contains(res.Payload, "/**/") {
		t.Fatalf("bypass payload %q does not look like an evasion", res.Payload)
	}
	if res.Sent == 0 {
		t.Fatal("no requests were sent")
	}
}

func TestRunRespectsBudget(t *testing.T) {
	srv := blockingServer(t)
	defer srv.Close()

	Reset()
	req := Request{
		Target: srv.URL, Param: "q", Budget: 1,
		Seed: "select password", Baseline: "select password",
	}
	cfg := testConfig()
	cfg.Thresholds.VariantsPerSeed = 3
	res, err := Run(context.Background(), req, NewHTTPSender(5*time.Second), cfg, nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Rounds > 1 {
		t.Fatalf("budget 1 but ran %d rounds", res.Rounds)
	}
	if res.Sent > 3 {
		t.Fatalf("budget 1 with 3 variants but sent %d requests", res.Sent)
	}
}

func TestRequestValidation(t *testing.T) {
	if err := (Request{}).Validate(); err == nil {
		t.Fatal("empty request should not validate")
	}
	if err := (Request{Target: "http://x", Param: "q"}).Validate(); err == nil {
		t.Fatal("budget-less request should not validate")
	}
	if err := (Request{Target: "http://x", Param: "q", Budget: 3}).Validate(); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
}

func TestSharedStoreTagsTargetAndParam(t *testing.T) {
	s := ResetShared()
	s.Put(Variant{Target: "http://t", Param: "q", Payload: "p1", Bypass: true})
	s.Put(Variant{Target: "http://t", Param: "id", Payload: "p2", Bypass: true})
	s.Put(Variant{Target: "http://other", Param: "q", Payload: "p3", Bypass: true})

	got := s.Get("http://t", "q")
	if len(got) != 1 || got[0].Payload != "p1" {
		t.Fatalf("Get(http://t,q) = %+v, want one row p1", got)
	}
	if got[0].Target != "http://t" || got[0].Param != "q" {
		t.Fatalf("variant not tagged with target/param: %+v", got[0])
	}
	if len(s.All()) != 3 {
		t.Fatalf("All() = %d rows, want 3", len(s.All()))
	}
	if s.Len() != 3 {
		t.Fatalf("Len() = %d, want 3 keys", s.Len())
	}
}

func TestScoreResponseMeasuresFourSignals(t *testing.T) {
	cfg := testConfig()
	base := Baseline{Status: 403, Length: 100, Timing: 50 * time.Millisecond, Body: "waf blocked: select"}
	resp := Response{Status: 200, Length: 250, Timing: 900 * time.Millisecond, Body: "ok, echoed=SELECT"}

	s := cfg.ScoreResponse(resp, base, "SELECT")
	if s.StatusDelta != 203 {
		t.Errorf("StatusDelta = %d, want 203", s.StatusDelta)
	}
	if s.LengthDelta <= 0 {
		t.Errorf("LengthDelta = %v, want > 0", s.LengthDelta)
	}
	if s.TimingDeltaMs < 400 {
		t.Errorf("TimingDeltaMs = %v, want >= 400", s.TimingDeltaMs)
	}
	if !s.Reflected || s.ReflectionRatio <= 0 {
		t.Errorf("Reflected = %v ratio %v, want reflected", s.Reflected, s.ReflectionRatio)
	}
	if !s.Bypass {
		t.Errorf("Bypass = false, want true (block cleared); reasons=%v", s.Reasons)
	}
}

func TestMutateIsDeterministic(t *testing.T) {
	a := Mutate("select", 3, 6)
	b := Mutate("select", 3, 6)
	if len(a) != len(b) {
		t.Fatalf("lengths differ: %d vs %d", len(a), len(b))
	}
	for i := range a {
		if a[i] != b[i] {
			t.Fatalf("round 3 mutator %d differs: %q vs %q", i, a[i], b[i])
		}
	}
	if len(Mutate("select", 4, 6)) == 0 {
		t.Fatal("Mutate returned nothing")
	}
}
