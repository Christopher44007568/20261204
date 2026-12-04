// state.mjs — local persistence and run-record factories. Everything here
// stays in the browser localStorage of the local simulation environment.

export const STORAGE_KEYS = {
  schema: 'ipbbench.schema.v1',
  customSamples: 'ipbbench.customSamples.v1',
  runs: 'ipbbench.runs.v1',
  confirmed: 'ipbbench.confirmed.v1',
  role: 'ipbbench.role.v1',
};

export function loadJSON(key, fallback) {
  try {
    const raw = localStorage.getItem(key);
    if (!raw) return fallback;
    return JSON.parse(raw);
  } catch {
    return fallback;
  }
}

export function saveJSON(key, value) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
    return true;
  } catch {
    return false;
  }
}

export function clearKey(key) {
  try { localStorage.removeItem(key); } catch { /* ignore */ }
}

export function formatTime(ms) {
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, '0');
  return `${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}.${String(d.getMilliseconds()).padStart(3, '0')}`;
}

export function formatDateTime(ms) {
  const d = new Date(ms);
  const p = (n) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())} ${p(d.getHours())}:${p(d.getMinutes())}:${p(d.getSeconds())}`;
}

let runSeq = 0;
export function createRun(scenario) {
  runSeq += 1;
  const now = Date.now();
  return {
    id: `run_${now.toString(36)}_${runSeq}_${Math.random().toString(36).slice(2, 6)}`,
    scenarioId: scenario.id,
    title: scenario.title,
    summary: scenario.summary,
    startedAt: now,
    finishedAt: null,
    confirmedAt: null,
    status: 'running',
    checks: [],
    timeline: [],
    requestIds: [],
  };
}

export function verdictOf(run) {
  if (run.status === 'running') return 'running';
  return run.checks.length > 0 && run.checks.every((c) => c.ok) ? 'pass' : 'fail';
}
