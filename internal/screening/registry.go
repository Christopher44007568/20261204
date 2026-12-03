package screening

import "sort"

// Registry is the versioned catalogue of screening rules. Replacing rules
// bumps the rule-set version; manual exceptions approved against an older
// rule version are then flagged for re-verification.
type Registry struct {
	rules          []Rule
	ruleSetVersion int
	versionsByRule map[string]int
}

// NewRegistry builds a registry seeded with the default rules.
func NewRegistry() *Registry {
	r := &Registry{versionsByRule: map[string]int{}}
	r.ReplaceRules(DefaultRules())
	r.ruleSetVersion = 1
	return r
}

// Rules returns all rules ordered by ID.
func (r *Registry) Rules() []Rule {
	out := make([]Rule, len(r.rules))
	copy(out, r.rules)
	return out
}

// RuleSetVersion is the current global version, bumped on every rule update.
func (r *Registry) RuleSetVersion() int { return r.ruleSetVersion }

// RuleVersion returns the current version of one rule.
func (r *Registry) RuleVersion(ruleID string) (int, bool) {
	v, ok := r.versionsByRule[ruleID]
	return v, ok
}

// ReplaceRules installs a new rule set. Any rule whose definition changed
// gets its per-rule version bumped, and the rule-set version is bumped.
func (r *Registry) ReplaceRules(next []Rule) {
	newVersions := map[string]int{}
	changed := false
	for _, rule := range next {
		prev, existed := r.versionsByRule[rule.ID()]
		switch {
		case !existed:
			newVersions[rule.ID()] = rule.Version()
			changed = true
		case prev != rule.Version():
			newVersions[rule.ID()] = rule.Version()
			changed = true
		default:
			newVersions[rule.ID()] = prev
		}
	}
	if len(r.rules) != len(next) {
		changed = true
	}
	r.rules = sortedRules(next)
	r.versionsByRule = newVersions
	if r.ruleSetVersion == 0 {
		r.ruleSetVersion = 1
	} else if changed {
		r.ruleSetVersion++
	}
}

// StaleExceptions returns exception IDs whose rule version no longer matches
// the registered rule, or whose rule no longer exists.
func (r *Registry) StaleExceptions(exceptions []ManualException) []string {
	var stale []string
	for _, exc := range exceptions {
		current, ok := r.versionsByRule[exc.RuleID]
		if !ok || current != exc.RuleVersion {
			stale = append(stale, exc.ID)
		}
	}
	sort.Strings(stale)
	return stale
}

func sortedRules(in []Rule) []Rule {
	out := make([]Rule, len(in))
	copy(out, in)
	sort.Slice(out, func(i, j int) bool { return out[i].ID() < out[j].ID() })
	return out
}
