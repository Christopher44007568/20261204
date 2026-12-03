// Package policy evaluates sandbox download metadata against host policy.
//
// Every download is checked on four axes before any user prompt is shown:
// MIME type, byte size, originating sandbox and content digest.
package policy

import (
	"errors"
	"fmt"
)

// Violation codes are stable strings so the web gateway can branch on them.
const (
	ViolationMIME      = "mime_not_allowed"
	ViolationSize      = "size_exceeded"
	ViolationOrigin    = "origin_not_allowed"
	ViolationDigest    = "digest_mismatch"
	ViolationMalformed = "malformed_request"
)

// Metadata describes a Blob download requested from inside a sandbox.
type Metadata struct {
	RequestID   string `json:"requestId"`
	SandboxID   string `json:"sandboxId"`
	Origin      string `json:"origin"`
	Filename    string `json:"filename"`
	MIME        string `json:"mime"`
	Size        int64  `json:"size"`
	SHA256      string `json:"SHA256,omitempty"`
	ExpectedSHA string `json:"expectedSha256,omitempty"`
}

// Config holds the host-side download policy.
type Config struct {
	AllowedMIMEs   map[string]bool
	MaxSizeBytes   int64
	AllowedOrigins map[string]bool
	RequireDigest  bool
}

// Violation identifies one failed policy axis.
type Violation struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// Decision is the service verdict for one download request.
type Decision struct {
	Allowed    bool        `json:"allowed"`
	Reason     string      `json:"reason,omitempty"`
	Violations []Violation `json:"violations,omitempty"`
}

// Evaluate validates metadata against cfg and returns every violation found.
func Evaluate(cfg Config, md Metadata) (Decision, error) {
	var violations []Violation

	if md.RequestID == "" || md.SandboxID == "" || md.Filename == "" {
		return Decision{}, errors.New("requestId, sandboxId and filename are required")
	}
	if md.Size < 0 {
		return Decision{}, errors.New("size must be non-negative")
	}

	if len(cfg.AllowedMIMEs) > 0 && !cfg.AllowedMIMEs[md.MIME] {
		violations = append(violations, Violation{
			Code:    ViolationMIME,
			Message: fmt.Sprintf("mime %q is not on the allow list", md.MIME),
		})
	}

	if cfg.MaxSizeBytes > 0 && md.Size > cfg.MaxSizeBytes {
		violations = append(violations, Violation{
			Code:    ViolationSize,
			Message: fmt.Sprintf("size %d exceeds limit %d", md.Size, cfg.MaxSizeBytes),
		})
	}

	if len(cfg.AllowedOrigins) > 0 && !cfg.AllowedOrigins[md.Origin] {
		violations = append(violations, Violation{
			Code:    ViolationOrigin,
			Message: fmt.Sprintf("origin %q is not on the allow list", md.Origin),
		})
	}

	if cfg.RequireDigest {
		if md.SHA256 == "" {
			violations = append(violations, Violation{
				Code:    ViolationDigest,
				Message: "digest is required but missing",
			})
		} else if md.ExpectedSHA != "" && md.SHA256 != md.ExpectedSHA {
			violations = append(violations, Violation{
				Code:    ViolationDigest,
				Message: "digest does not match the expected content hash",
			})
		}
	}

	if len(violations) > 0 {
		return Decision{
			Allowed:    false,
			Reason:     "policy_denied",
			Violations: violations,
		}, nil
	}

	return Decision{Allowed: true, Reason: "policy_ok"}, nil
}
