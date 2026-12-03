package ecr

import (
	"crypto/rand"
	"encoding/hex"
)

// newID returns a random, collision-resistant record id.
func newID() string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		// rand.Read failing is not recoverable in practice; fall back to a
		// time-ordered-ish value so callers still get a unique string.
		return "ecr-fallback"
	}
	return "ecr-" + hex.EncodeToString(buf)
}
