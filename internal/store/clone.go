package store

import "pubcheck/internal/domain"

func cloneChecks(items []domain.Check) []domain.Check {
	out := make([]domain.Check, len(items))
	for index, item := range items {
		copied := item
		if item.Findings != nil {
			copied.Findings = append([]domain.Finding(nil), item.Findings...)
		}
		if item.RetainedEvidence != nil {
			retained := *item.RetainedEvidence
			retained.Findings = append([]domain.Finding(nil), item.RetainedEvidence.Findings...)
			copied.RetainedEvidence = &retained
		}
		out[index] = copied
	}
	return out
}

func cloneBlocks(items []domain.Block) []domain.Block {
	out := make([]domain.Block, len(items))
	copy(out, items)
	return out
}

func clonePackages(items []domain.Package) []domain.Package {
	out := make([]domain.Package, len(items))
	for index, item := range items {
		copied := item
		copied.CheckSnapshot = cloneChecks(item.CheckSnapshot)
		out[index] = copied
	}
	return out
}

func cloneDocument(doc *domain.Document) *domain.Document {
	copied := *doc
	copied.Blocks = cloneBlocks(doc.Blocks)
	copied.Checks = cloneChecks(doc.Checks)
	copied.Packages = clonePackages(doc.Packages)
	return &copied
}
