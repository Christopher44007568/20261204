package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"pubcheck/internal/domain"
)

// BuildPackage validates that every check passed against the current
// fingerprints and stages a package carrying the final version fingerprint.
func (s *Store) BuildPackage(docID string) (*domain.Package, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	if len(doc.Checks) == 0 {
		return nil, fmt.Errorf("%w: no checks have been run", ErrBuildBlocked)
	}
	required := map[string]bool{
		domain.CheckCopyright:   false,
		domain.CheckLink:        false,
		domain.CheckSensitive:   false,
		domain.CheckReleaseNote: false,
	}
	var latestChecked = doc.Checks[0].CheckedAt
	for _, check := range doc.Checks {
		required[check.Type] = true
		if check.CheckedAt.After(latestChecked) {
			latestChecked = check.CheckedAt
		}
		if check.Status != domain.StatusPassed {
			return nil, fmt.Errorf("%w: check %s is %s", ErrBuildBlocked, check.ID, check.Status)
		}
		if check.Type != domain.CheckReleaseNote && check.ContentFingerprint != s.blockFingerprint(doc, check.Location.BlockID) {
			return nil, fmt.Errorf("%w: check %s fingerprint is stale", ErrBuildBlocked, check.ID)
		}
	}
	for checkType, present := range required {
		if !present {
			return nil, fmt.Errorf("%w: missing %s checks", ErrBuildBlocked, checkType)
		}
	}
	currentFingerprint := domain.DocumentFingerprint(doc.Blocks, doc.ReleaseNote)
	for index := range doc.Packages {
		target := &doc.Packages[index]
		if target.Status == domain.PackageStaged || target.Status == domain.PackagePublished {
			if target.ExportPath != "" {
				_ = os.Remove(target.ExportPath)
			}
			target.Status = domain.PackageRevoked
			target.FailureReason = "superseded by a new build"
		}
	}
	pkg := domain.Package{
		ID:                 domain.HashString("package:" + docID + ":" + currentFingerprint)[:16],
		DocID:              docID,
		Status:             domain.PackageStaged,
		VersionFingerprint: currentFingerprint,
		CheckSnapshot:      cloneChecks(doc.Checks),
		CheckedAt:          latestChecked,
		BuiltAt:            s.clock().UTC(),
	}
	doc.Packages = append(doc.Packages, pkg)
	copied := pkg
	return &copied, nil
}

// ExportPackage atomically writes the staged package. Any prior publishable
// package is revoked before writing, so a failed export cannot leave an old
// package that still looks publishable.
func (s *Store) ExportPackage(docID, packageID string, forceFail bool) (*domain.Package, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	doc, ok := s.docs[docID]
	if !ok {
		return nil, ErrNotFound
	}
	index := -1
	for candidate := range doc.Packages {
		if doc.Packages[candidate].ID == packageID {
			index = candidate
			break
		}
	}
	if index < 0 {
		return nil, ErrNotFound
	}
	pkg := &doc.Packages[index]
	if pkg.Status != domain.PackageStaged {
		return nil, fmt.Errorf("%w: package %s is not staged", ErrBuildBlocked, packageID)
	}
	for candidate := range doc.Packages {
		target := &doc.Packages[candidate]
		if target.ID == packageID {
			continue
		}
		if target.Status == domain.PackagePublished {
			oldPath := filepath.Join(s.exportDir, target.ID+".json")
			if target.ExportPath != "" {
				oldPath = target.ExportPath
			}
			_ = os.Remove(oldPath)
			target.Status = domain.PackageRevoked
			target.FailureReason = "revoked before exporting replacement package"
		}
	}
	if forceFail {
		s.failPackage(pkg, "simulated export failure")
		return nil, fmt.Errorf("%w: simulated failure", ErrExportFailed)
	}
	payload, err := json.MarshalIndent(buildManifest(doc, pkg), "", "  ")
	if err != nil {
		s.failPackage(pkg, "manifest encoding failed: "+err.Error())
		return nil, fmt.Errorf("%w: %v", ErrExportFailed, err)
	}
	digest := domain.HashBytes(payload)
	path := filepath.Join(s.exportDir, packageID+".json")
	if err := s.exporter.Write(path, payload); err != nil {
		s.failPackage(pkg, "export write failed: "+err.Error())
		return nil, fmt.Errorf("%w: %v", ErrExportFailed, err)
	}
	pkg.Status = domain.PackagePublished
	pkg.ExportPath = path
	pkg.ReleaseDigest = digest
	pkg.FailureReason = ""
	copied := *pkg
	copied.CheckSnapshot = cloneChecks(pkg.CheckSnapshot)
	return &copied, nil
}

func (s *Store) failPackage(pkg *domain.Package, reason string) {
	pkg.Status = domain.PackageFailed
	pkg.FailureReason = reason
}

func (s *Store) blockFingerprint(doc *domain.Document, blockID string) string {
	for _, block := range doc.Blocks {
		if block.ID == blockID {
			return block.Fingerprint
		}
	}
	return ""
}

func buildManifest(doc *domain.Document, pkg *domain.Package) map[string]any {
	return map[string]any{
		"packageId":          pkg.ID,
		"docId":              doc.ID,
		"versionFingerprint": pkg.VersionFingerprint,
		"checkedAt":          pkg.CheckedAt,
		"builtAt":            pkg.BuiltAt,
		"releaseNote":        doc.ReleaseNote,
		"blocks":             doc.Blocks,
		"checks":             pkg.CheckSnapshot,
	}
}
