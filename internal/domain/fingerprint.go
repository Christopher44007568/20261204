package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// HashBytes returns the hex-encoded SHA-256 digest of data.
func HashBytes(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// HashString returns the hex-encoded SHA-256 digest of a string.
func HashString(value string) string {
	return HashBytes([]byte(value))
}

// BlockFingerprint fingerprints one content block independently so that a
// change only invalidates checks pointing at that block.
func BlockFingerprint(kind, content string) string {
	return HashString("block:" + kind + "\x00" + content)
}

// ReleaseDigest fingerprints the release note fields. Editing the note always
// produces a new digest, even when no other content changed.
func ReleaseDigest(version, date, summary string) string {
	return HashString("release-note:" + version + "\x00" + date + "\x00" + summary)
}

// DocumentFingerprint is the whole-document version fingerprint. It mixes
// every block fingerprint with the release-note digest so the package
// fingerprint always matches the final content including version notes.
func DocumentFingerprint(blocks []Block, note ReleaseNote) string {
	parts := make([]string, 0, len(blocks)+1)
	for _, block := range blocks {
		parts = append(parts, block.ID+"="+block.Fingerprint)
	}
	parts = append(parts, "release="+note.Digest)
	payload, _ := json.Marshal(parts)
	return HashBytes(payload)
}

// CheckID is deterministic so identical checks produce stable IDs across
// repeated test runs.
func CheckID(docID, checkType string, loc Location) string {
	raw := "check:" + docID + ":" + checkType + ":" +
		loc.BlockID + ":" + loc.BlockKind + ":" + loc.Label
	return HashString(raw)[:16]
}

// OperationID gives batch operations deterministic, repeatable record IDs.
func OperationID(kind string, payload any) string {
	data, _ := json.Marshal(payload)
	return HashString("op:" + kind + ":" + string(data))[:16]
}
