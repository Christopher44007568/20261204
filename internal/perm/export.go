package perm

import (
	"encoding/json"
	"fmt"
)

// Export serializes the complete permission configuration: host capabilities,
// default layer, inheritance profiles and assignments, plugin manifests and
// build-bound explicit overrides, plus the computed matrix snapshot and the
// review queue. Re-importing the bundle restores every provenance layer, so
// the default/inherited/explicit source labels survive a round trip.
func (s *Store) Export() ExportBundle {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.exportLocked()
}

// ExportJSON is the convenience encoding used by the HTTP endpoint.
func (s *Store) ExportJSON() ([]byte, error) {
	return json.MarshalIndent(s.Export(), "", "  ")
}

func (s *Store) exportLocked() ExportBundle {
	bundle := ExportBundle{
		Format:        ExportFormat,
		SchemaVersion: ExportSchemaV1,
		ExportedAt:    s.now(),
		Exporter:      "plugin-perm-server",
		Host:          s.host,
		Defaults:      map[Capability]Decision{},
		Profiles:      map[string]PolicyProfile{},
		PluginProfile: map[string]string{},
		Plugins:       []ExportPlugin{},
		Matrix:        s.matrixLocked().Cells,
		ReviewItems:   []ReviewItem{},
	}
	for cap, d := range s.defaults {
		bundle.Defaults[cap] = d
	}
	for id, p := range s.profiles {
		rules := map[Capability]Decision{}
		for c, d := range p.Rules {
			rules[c] = d
		}
		p.Rules = rules
		bundle.Profiles[id] = p
	}
	for _, p := range s.listPluginsLocked() {
		bundle.PluginProfile[p.ID] = p.Profile
		ep := ExportPlugin{Plugin: p, Overrides: []Override{}}
		for _, ov := range s.overrides {
			if ov.PluginID == p.ID && ov.BuildID == p.BuildID {
				ep.Overrides = append(ep.Overrides, ov)
			}
		}
		bundle.Plugins = append(bundle.Plugins, ep)
	}
	for _, id := range s.reviewOrder {
		bundle.ReviewItems = append(bundle.ReviewItems, *s.reviews[id])
	}
	return bundle
}

// Import validates and restores an exported bundle. Matched plugins keep their
// current build identity (the rebuild boundary is never crossed implicitly);
// explicit rules are restored as imported overrides carrying their original
// decision and the import batch provenance. Unmatched plugins are registered
// from the bundle with their exported build identity.
func (s *Store) Import(raw []byte) (ImportReport, error) {
	var bundle ExportBundle
	if err := json.Unmarshal(raw, &bundle); err != nil {
		return ImportReport{}, fmt.Errorf("%w: invalid JSON: %v", ErrBadBundle, err)
	}
	if bundle.Format != ExportFormat {
		return ImportReport{}, fmt.Errorf("%w: format must be %q", ErrBadBundle, ExportFormat)
	}
	if bundle.SchemaVersion != ExportSchemaV1 {
		return ImportReport{}, fmt.Errorf("%w: unsupported schema version %d", ErrBadBundle, bundle.SchemaVersion)
	}
	if len(bundle.Plugins) == 0 {
		return ImportReport{}, fmt.Errorf("%w: bundle contains no plugins", ErrBadBundle)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	batchID := fmt.Sprintf("imp-%d", s.idSeq+1)
	s.idSeq++
	report := ImportReport{
		BatchID:          batchID,
		ImportedAt:       s.now(),
		PreservedSources: map[string]int{},
		Warnings:         []string{},
	}

	// Restore the default layer (fill missing capabilities conservatively).
	if len(bundle.Defaults) > 0 {
		next := map[Capability]Decision{}
		for _, cap := range AllCapabilities {
			if d, ok := bundle.Defaults[cap]; ok && (d == DecisionAllow || d == DecisionDeny) {
				next[cap] = d
			} else {
				next[cap] = DecisionDeny
			}
		}
		s.defaults = next
	}

	// Restore inheritance profiles.
	if len(bundle.Profiles) > 0 {
		s.profiles = map[string]PolicyProfile{}
		for id, prof := range bundle.Profiles {
			rules := map[Capability]Decision{}
			for cap, d := range prof.Rules {
				if validCapability(cap) && (d == DecisionAllow || d == DecisionDeny) {
					rules[cap] = d
				}
			}
			prof.ID = id
			prof.Rules = rules
			s.profiles[id] = prof
		}
		report.ProfilesSaved = len(s.profiles)
	}

	var savedOverrides []Override
	for _, ep := range bundle.Plugins {
		if ep.ID == "" || len(ep.Declared) == 0 {
			report.Warnings = append(report.Warnings, "跳过缺少 id 或声明清单的插件")
			continue
		}
		targetBuild := ep.BuildID
		existing, matched := s.plugins[ep.ID]
		if matched {
			existing.Name = ep.Name
			existing.Version = ep.Version
			existing.Origin = ep.Origin
			existing.Description = ep.Description
			existing.Profile = ep.Profile
			existing.Declared = append([]Capability(nil), ep.Declared...)
			targetBuild = existing.BuildID
			report.PluginsMatched++
		} else {
			p := ep.Plugin
			p.Declared = append([]Capability(nil), ep.Declared...)
			s.plugins[p.ID] = &p
			s.builds[p.ID] = []BuildRecord{{
				PluginID: p.ID, BuildID: p.BuildID, Generation: p.Generation,
				Current: true, CreatedAt: p.InstalledAt, Note: "由配置导入注册",
			}}
			report.PluginsCreated++
		}

		for _, ov := range ep.Overrides {
			if !validCapability(ov.Capability) {
				report.Warnings = append(report.Warnings, fmt.Sprintf("%s: 未知能力 %q 已跳过", ep.ID, ov.Capability))
				continue
			}
			if !containsCap(ep.Declared, ov.Capability) {
				// Invariant: imported config can never auto-grant a capability
				// the plugin manifest does not declare.
				report.Warnings = append(report.Warnings, fmt.Sprintf(
					"%s/%s 未在清单声明，导入的显式规则被拒绝", ep.ID, ov.Capability))
				continue
			}
			if ov.Decision != DecisionAllow && ov.Decision != DecisionDeny {
				report.Warnings = append(report.Warnings, fmt.Sprintf("%s/%s 非法决定 %q 已跳过", ep.ID, ov.Capability, ov.Decision))
				continue
			}
			restored := Override{
				PluginID:   ep.ID,
				BuildID:    targetBuild,
				Capability: ov.Capability,
				Decision:   ov.Decision,
				Origin:     OriginImport,
				BatchID:    batchID,
				Reason:     ov.Reason,
				CreatedAt:  ov.CreatedAt,
				UpdatedAt:  s.now(),
			}
			if restored.CreatedAt.IsZero() {
				restored.CreatedAt = s.now()
			}
			s.overrides[overrideKey(ep.ID, targetBuild, ov.Capability)] = restored
			savedOverrides = append(savedOverrides, restored)
			report.OverridesSaved++
		}
	}

	report.ReviewItemsOpened = s.addImportedReviewsLocked(batchID, savedOverrides)
	s.revision++

	// Tally the provenance actually present after restore (source preservation
	// verification for the caller/UI).
	for _, cell := range s.matrixLocked().Cells {
		report.PreservedSources[string(cell.Source)]++
	}
	return report, nil
}
