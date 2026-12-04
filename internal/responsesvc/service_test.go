package responsesvc

import "testing"

func TestFireRuleConsumptionAndInfinite(t *testing.T) {
	s := New()
	s.SetLateDelay(0)
	s.Arm([]Rule{{Target: "page:home", Status: 503, Reason: "boom", Times: 1}})

	f := s.Fire("page:home", "/x")
	if f == nil || f.Status != 503 || f.Reason != "boom" {
		t.Fatalf("first fire should hit rule: %+v", f)
	}
	if f := s.Fire("page:home", "/x"); f != nil {
		t.Fatal("one-shot rule must be exhausted")
	}

	s.AddRule(Rule{Target: "*", Status: 500, Times: 0, Reason: "always"})
	if f := s.Fire("page:any", "/y"); f == nil || f.Status != 500 {
		t.Fatalf("infinite wildcard rule should keep firing: %+v", f)
	}
	if f := s.Fire("late:any", "/z"); f == nil {
		t.Fatal("wildcard must match every target")
	}
}

func TestFireAnyCandidateTargets(t *testing.T) {
	s := New()
	s.Arm([]Rule{{Target: "page:quickstart", Status: 404, Reason: "missing", Times: 1}})
	f := s.FireAny([]string{"logical:pages/quickstart.html", "page:quickstart"}, "/__pack/page/quickstart")
	if f == nil || f.Status != 404 {
		t.Fatalf("FireAny should match second candidate: %+v", f)
	}
}

func TestReplayRearmsScript(t *testing.T) {
	s := New()
	s.Arm([]Rule{{Target: "late:late", Status: 503, Times: 1, DelayMS: 0}})
	if s.Fire("late:late", "") == nil {
		t.Fatal("first fire expected")
	}
	if s.Fire("late:late", "") != nil {
		t.Fatal("rule should be consumed")
	}
	if n := s.Replay(); n != 1 {
		t.Fatalf("replay steps=%d want 1", n)
	}
	if f := s.Fire("late:late", ""); f == nil || f.Status != 503 {
		t.Fatalf("replay must re-arm one-shot rule: %+v", f)
	}
	s.Reset()
	if s.Replay() != 0 {
		t.Fatal("reset clears replay script")
	}
}

func TestLateVerdictHealthyThenInjected(t *testing.T) {
	s := New()
	s.SetLateDelay(0)
	v := s.LateVerdict("home")
	if v.Status != "available" || v.Injected || v.Source != "response-service" {
		t.Fatalf("healthy verdict wrong: %+v", v)
	}
	s.Arm([]Rule{{Target: "late:home", Status: 503, Reason: "scripted disagreement", Times: 1}})
	v = s.LateVerdict("home")
	if v.Status != "unavailable" || !v.Injected || v.Reason != "scripted disagreement" {
		t.Fatalf("injected verdict wrong: %+v", v)
	}
	if v.LatencyMS < 0 {
		t.Fatal("latency must be recorded")
	}
}

func TestAuditRingRecordsEvents(t *testing.T) {
	s := New()
	s.RecordDeny("logical:x", "/x", "nope")
	s.RecordControl("late-dropped", "late", "stale epoch")
	ev := s.Audit()
	if len(ev) < 2 {
		t.Fatalf("audit events=%d", len(ev))
	}
	if ev[0].Kind != "mapping-deny" || ev[0].Seq != 1 {
		t.Fatalf("first audit event wrong: %+v", ev[0])
	}
}

func TestConfigSnapshot(t *testing.T) {
	s := New()
	s.SetLateDelay(12)
	s.AddRule(Rule{Target: "page:a", Status: 500, Times: 2})
	cfg := s.Config()
	if cfg.DefaultLateDelayMS != 12 || cfg.ScriptSteps != 1 || len(cfg.Rules) != 1 {
		t.Fatalf("config wrong: %+v", cfg)
	}
	if cfg.Rules[0].Remaining != 2 {
		t.Fatalf("remaining=%d", cfg.Rules[0].Remaining)
	}
}
