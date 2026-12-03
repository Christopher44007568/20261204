package policy

import "testing"

func testConfig() Config {
	return Config{
		AllowedMIMEs:   map[string]bool{"application/pdf": true, "image/png": true},
		MaxSizeBytes:   1024,
		AllowedOrigins: map[string]bool{"null": true},
		RequireDigest:  true,
	}
}

func TestEvaluateAllowsCompliantMetadata(t *testing.T) {
	md := Metadata{
		RequestID: "r1", SandboxID: "sbx", Origin: "null",
		Filename: "a.pdf", MIME: "application/pdf", Size: 512,
		SHA256: "abc", ExpectedSHA: "abc",
	}
	decision, err := Evaluate(testConfig(), md)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !decision.Allowed {
		t.Fatalf("expected allowed, got %+v", decision)
	}
}

func TestEvaluateReportsEveryViolation(t *testing.T) {
	md := Metadata{
		RequestID: "r2", SandboxID: "sbx", Origin: "https://evil.example",
		Filename: "a.bin", MIME: "application/x-evil", Size: 4096,
		SHA256: "aaa", ExpectedSHA: "bbb",
	}
	decision, err := Evaluate(testConfig(), md)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if decision.Allowed {
		t.Fatal("expected denial")
	}
	want := map[string]bool{
		ViolationMIME: false, ViolationSize: false,
		ViolationOrigin: false, ViolationDigest: false,
	}
	for _, violation := range decision.Violations {
		if _, ok := want[violation.Code]; !ok {
			t.Fatalf("unexpected violation %q", violation.Code)
		}
		want[violation.Code] = true
	}
	for code, found := range want {
		if !found {
			t.Fatalf("missing violation %q", code)
		}
	}
}

func TestEvaluateRejectsMalformedMetadata(t *testing.T) {
	if _, err := Evaluate(testConfig(), Metadata{SandboxID: "x"}); err == nil {
		t.Fatal("expected error for missing request id/filename")
	}
	if _, err := Evaluate(testConfig(), Metadata{
		RequestID: "r", SandboxID: "s", Filename: "f", Size: -1,
	}); err == nil {
		t.Fatal("expected error for negative size")
	}
}
