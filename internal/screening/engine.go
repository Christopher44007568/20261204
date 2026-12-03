package screening

import (
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"
)

// Clock allows tests to control time for expiry checks.
type Clock func() time.Time

// cachedRule keeps the last RuleResult together with the hash of the field
// values it depended on. Unchanged dependencies let a later evaluation reuse
// the result instead of recomputing it.
type cachedRule struct {
	ruleID    string
	fieldHash string
	result    RuleResult
}

// Engine evaluates applications against the registry rules.
type Engine struct {
	registry *Registry
	now      Clock
	cache    map[string][]cachedRule
}

// NewEngine constructs an engine over the given registry.
func NewEngine(registry *Registry, now Clock) *Engine {
	if now == nil {
		now = time.Now
	}
	return &Engine{registry: registry, now: now, cache: map[string][]cachedRule{}}
}

// EvaluateRequest controls how one evaluation run treats the cache.
type EvaluateRequest struct {
	ApplicationID string
	Fields        ApplicationFields
	Exceptions    []ManualException
	// ChangedFields, when non-nil, restricts recomputation to rules depending
	// on these fields plus any rule with no usable cache entry.
	ChangedFields map[string]bool
}

// Evaluate runs the screening rules and merges manual exceptions into the
// decision path. All failing rules are reported; no short-circuit.
func (e *Engine) Evaluate(req EvaluateRequest) Evaluation {
	now := e.now()
	activeByRule := map[string]ManualException{}
	var expiredIDs, staleIDs []string
	for _, exc := range req.Exceptions {
		currentVersion, ruleExists := e.registry.RuleVersion(exc.RuleID)
		switch {
		case !ruleExists || currentVersion != exc.RuleVersion:
			staleIDs = append(staleIDs, exc.ID)
		case !exc.IsActive(now):
			expiredIDs = append(expiredIDs, exc.ID)
		default:
			activeByRule[exc.RuleID] = exc
		}
	}

	previous := map[string]cachedRule{}
	for _, c := range e.cache[req.ApplicationID] {
		previous[c.ruleID] = c
	}

	results := make([]RuleResult, 0, len(e.registry.Rules()))
	var reused, recomputed, passedIDs, failedIDs, overrideIDs, appliedExceptions []string

	for _, rule := range e.registry.Rules() {
		depHash := dependencyHash(rule, req.Fields)
		cached, hasCache := previous[rule.ID()]
		dependsOnChange := req.ChangedFields != nil && intersects(rule.DependsOn(), req.ChangedFields)

		var result RuleResult
		if hasCache && !dependsOnChange && cached.fieldHash == depHash &&
			cached.result.RuleVersion == currentVersionOf(e.registry, rule.ID()) {
			result = cached.result
			reused = append(reused, rule.ID())
		} else {
			passed, message := rule.Eval(req.Fields)
			result = RuleResult{
				RuleID:      rule.ID(),
				Name:        rule.Name(),
				Category:    rule.Category(),
				RuleVersion: currentVersionOf(e.registry, rule.ID()),
				Passed:      passed,
				Message:     message,
				DependsOn:   append([]string(nil), rule.DependsOn()...),
			}
			recomputed = append(recomputed, rule.ID())
		}

		if !result.Passed {
			if exc, ok := activeByRule[rule.ID()]; ok {
				result.ExceptionID = exc.ID
				result.ExceptionNote = "人工例外覆盖: " + exc.ApprovalSource + " " + exc.ReferenceNo
				overrideIDs = append(overrideIDs, rule.ID())
				appliedExceptions = append(appliedExceptions, exc.ID)
			} else {
				failedIDs = append(failedIDs, rule.ID())
			}
		} else {
			passedIDs = append(passedIDs, rule.ID())
		}
		results = append(results, result)
		previous[rule.ID()] = cachedRule{ruleID: rule.ID(), fieldHash: depHash, result: result}
	}

	e.cache[req.ApplicationID] = cacheValues(previous, results)

	eligible := len(failedIDs) == 0
	return Evaluation{
		At:                  now,
		RuleSetVersion:      e.registry.RuleSetVersion(),
		Results:             results,
		Eligible:            eligible,
		AppliedExceptionIDs: appliedExceptions,
		Path: DecisionPath{
			TotalRules:        len(results),
			PassedRules:       passedIDs,
			FailedRules:       failedIDs,
			OverrideRules:     overrideIDs,
			ExpiredExceptions: sortedOrEmpty(expiredIDs),
			StaleExceptions:   sortedOrEmpty(staleIDs),
			ReusedRules:       reused,
			RecomputedRules:   recomputed,
		},
	}
}

// Invalidate drops cached results for one application.
func (e *Engine) Invalidate(applicationID string) {
	delete(e.cache, applicationID)
}

func currentVersionOf(r *Registry, ruleID string) int {
	v, _ := r.RuleVersion(ruleID)
	return v
}

func intersects(deps []string, changed map[string]bool) bool {
	for _, dep := range deps {
		if changed[dep] {
			return true
		}
	}
	return false
}

func dependencyHash(rule Rule, f ApplicationFields) string {
	h := sha256.New()
	for _, dep := range rule.DependsOn() {
		h.Write([]byte(dep))
		h.Write([]byte("="))
		h.Write([]byte(fieldDigest(dep, f)))
		h.Write([]byte(";"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func cacheValues(previous map[string]cachedRule, ordered []RuleResult) []cachedRule {
	out := make([]cachedRule, 0, len(ordered))
	for _, res := range ordered {
		out = append(out, previous[res.RuleID])
	}
	return out
}

func sortedOrEmpty(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	sort.Strings(in)
	return in
}
