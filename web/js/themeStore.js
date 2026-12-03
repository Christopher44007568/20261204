// Theme state with a real-reference dependency graph.
//
// Dependencies come from actual var() references in variable values
// and in registered component usages. Deleting a variable only
// invalidates components that (transitively) depend on it AND have
// no fallback default for the broken reference. Recomputation is
// incremental: the dirty scope follows real dependency edges and
// shrinks to what actually changed.

// Parses var() references out of a CSS value, balancing parentheses
// so nested fallbacks like var(--a, var(--b, red)) work.
// Returns [{ name, fallback }] where fallback is null when absent.
export function parseVarRefs(value) {
  const refs = [];
  let i = 0;
  while (i < value.length) {
    const start = value.indexOf('var(', i);
    if (start < 0) break;
    let depth = 1;
    let j = start + 4;
    while (j < value.length && depth > 0) {
      if (value[j] === '(') depth += 1;
      else if (value[j] === ')') depth -= 1;
      j += 1;
    }
    const inner = value.slice(start + 4, j - 1);
    const comma = inner.indexOf(',');
    if (comma < 0) {
      refs.push({ name: inner.trim(), fallback: null });
    } else {
      refs.push({
        name: inner.slice(0, comma).trim(),
        fallback: inner.slice(comma + 1).trim(),
      });
    }
    i = j;
  }
  return refs;
}

export class ThemeStore {
  constructor() {
    this.variables = new Map(); // name -> { value, kind }
    this.varRefs = new Map(); // name -> Set<varName> it references
    this.components = new Map(); // id -> { id, label, usages: [{varName, fallback}] }
    this.componentStatus = new Map(); // id -> last computed status
  }

  setVariable(name, value, kind = 'other') {
    this.variables.set(name, { value, kind });
    const refs = parseVarRefs(value).map((r) => r.name);
    this.varRefs.set(name, new Set(refs));
  }

  hasVariable(name) {
    return this.variables.has(name);
  }

  registerComponent(id, label, usages) {
    this.components.set(id, { id, label, usages });
    this.componentStatus.delete(id);
  }

  // Names of variables that transitively depend on `name`.
  dependentVariables(name) {
    const result = new Set();
    let changed = true;
    result.add(name);
    while (changed) {
      changed = false;
      for (const [varName, refs] of this.varRefs) {
        if (result.has(varName)) continue;
        for (const ref of refs) {
          if (result.has(ref)) {
            result.add(varName);
            changed = true;
            break;
          }
        }
      }
    }
    result.delete(name);
    return result;
  }

  // Resolves a variable, following var() chains. Returns
  // { ok, value, missing } where missing is the first broken ref.
  resolveVariable(name, seen = new Set()) {
    if (seen.has(name)) return { ok: false, value: null, missing: name };
    seen.add(name);
    const entry = this.variables.get(name);
    if (!entry) return { ok: false, value: null, missing: name };
    for (const ref of parseVarRefs(entry.value)) {
      const inner = this.resolveVariable(ref.name, seen);
      if (!inner.ok && ref.fallback === null) {
        return { ok: false, value: null, missing: inner.missing };
      }
    }
    return { ok: true, value: entry.value, missing: null };
  }

  // Computes one component's state from its real usages:
  // 'ok'       - every referenced variable resolves
  // 'fallback' - some reference broke but a default value covers it
  // 'invalid'  - some reference broke with no default
  computeComponentState(id) {
    const comp = this.components.get(id);
    if (!comp) return null;
    const resolved = [];
    let status = 'ok';
    for (const usage of comp.usages) {
      const res = this.resolveVariable(usage.varName);
      if (res.ok) {
        resolved.push({ ...usage, status: 'ok', value: res.value });
      } else if (usage.fallback !== null) {
        resolved.push({ ...usage, status: 'fallback', value: usage.fallback });
        if (status === 'ok') status = 'fallback';
      } else {
        resolved.push({ ...usage, status: 'invalid', value: null });
        status = 'invalid';
      }
    }
    return { id, label: comp.label, status, resolved };
  }

  // Incremental recompute: given the variables that actually changed,
  // only components referencing those variables (directly or through
  // variable chains) are recomputed. Returns the components whose
  // status actually changed, so the UI re-renders the minimal set.
  recompute(changedVarNames) {
    const scope = new Set(changedVarNames);
    for (const name of changedVarNames) {
      for (const dep of this.dependentVariables(name)) scope.add(dep);
    }
    const changed = [];
    for (const [id, comp] of this.components) {
      const touches = comp.usages.some((u) => scope.has(u.varName));
      if (!touches) continue;
      const state = this.computeComponentState(id);
      if (this.componentStatus.get(id) !== state.status) {
        this.componentStatus.set(id, state.status);
        changed.push(state);
      }
    }
    return changed;
  }

  // Deletes a variable and recomputes only the affected scope.
  // Returns { affected, invalidatedVariables }.
  deleteVariable(name) {
    if (!this.variables.has(name)) {
      return { affected: [], invalidatedVariables: [] };
    }
    const dependents = this.dependentVariables(name);
    this.variables.delete(name);
    this.varRefs.delete(name);
    const invalidatedVariables = [...dependents].filter(
      (dep) => !this.resolveVariable(dep).ok,
    );
    const affected = this.recompute([name]);
    return { affected, invalidatedVariables };
  }

  // Transactional import: validates and stages every variable first.
  // If any staged value fails to resolve in a preview pass, nothing
  // is applied and the original theme is kept.
  applyImport(vars) {
    const snapshot = new Map(this.variables);
    const refsSnapshot = new Map(this.varRefs);
    try {
      const names = [];
      for (const v of vars) {
        this.setVariable(v.name, v.value, v.kind);
        names.push(v.name);
      }
      for (const v of vars) {
        const res = this.resolveVariable(v.name);
        if (!res.ok) {
          throw new Error(`preview failed for ${v.name}: missing ${res.missing}`);
        }
      }
      const affected = this.recompute(names);
      return { ok: true, affected };
    } catch (err) {
      this.variables = snapshot;
      this.varRefs = refsSnapshot;
      this.recompute([...snapshot.keys()]);
      return { ok: false, error: err.message, affected: [] };
    }
  }
}
