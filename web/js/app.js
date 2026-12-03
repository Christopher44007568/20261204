// Import flow wiring: parse -> per-item overwrite confirm -> commit.
// Preview failures keep the original theme; each import request can
// be cancelled independently through the Go mock service.

import { sanitizeCSS } from './cssSanitizer.js';
import { ThemeStore } from './themeStore.js';
import {
  DEMO_COMPONENTS,
  renderComponents,
  renderVariables,
  renderColorSwatches,
  renderSpacingBars,
} from './preview.js';

const store = new ThemeStore();
const els = {
  input: document.getElementById('css-input'),
  parseBtn: document.getElementById('parse-btn'),
  cancelBtn: document.getElementById('cancel-btn'),
  importBtn: document.getElementById('import-btn'),
  requestId: document.getElementById('request-id'),
  parseResult: document.getElementById('parse-result'),
  conflictPanel: document.getElementById('conflict-panel'),
  conflictList: document.getElementById('conflict-list'),
  importStatus: document.getElementById('import-status'),
  variableList: document.getElementById('variable-list'),
  colorPreview: document.getElementById('color-preview'),
  spacingPreview: document.getElementById('spacing-preview'),
  componentPreview: document.getElementById('component-preview'),
};

let pendingImport = null; // { requestId, variables, conflicts: Map<name, 'overwrite'|'skip'> }

const DEFAULT_THEME = [
  { name: '--color-primary', value: '#4f46e5', kind: 'color' },
  { name: '--color-accent', value: '#f59e0b', kind: 'color' },
  { name: '--color-surface', value: '#ffffff', kind: 'color' },
  { name: '--space-md', value: '16px', kind: 'spacing' },
  { name: '--radius-md', value: '8px', kind: 'radius' },
];

function initTheme() {
  for (const v of DEFAULT_THEME) store.setVariable(v.name, v.value, v.kind);
  for (const comp of DEMO_COMPONENTS) {
    store.registerComponent(comp.id, comp.label, comp.usages);
  }
  store.recompute([...store.variables.keys()]);
  renderAll();
}

function renderAll() {
  renderVariables(store, els.variableList, handleDelete);
  renderColorSwatches(store, els.colorPreview);
  renderSpacingBars(store, els.spacingPreview);
  renderComponents(store, els.componentPreview);
}

function handleDelete(name) {
  const { affected, invalidatedVariables } = store.deleteVariable(name);
  // Recompute scope already shrank to real dependents inside the store;
  // here we only re-render what changed.
  renderVariables(store, els.variableList, handleDelete);
  renderColorSwatches(store, els.colorPreview);
  renderSpacingBars(store, els.spacingPreview);
  if (affected.length === 0 && invalidatedVariables.length === 0) return;
  renderComponents(store, els.componentPreview);
}

async function postJSON(url, body) {
  const res = await fetch(url, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

async function handleParse() {
  const css = els.input.value;
  els.parseResult.innerHTML = '';
  els.conflictPanel.hidden = true;
  els.importBtn.disabled = true;
  let parsed;
  let requestId = null;
  try {
    const data = await postJSON('/api/theme-import/parse', { css });
    parsed = data;
    requestId = data.requestId;
    els.requestId.textContent = `请求 ${requestId}`;
    els.cancelBtn.disabled = false;
  } catch (err) {
    // Server unreachable: fall back to local sanitization only.
    parsed = sanitizeCSS(css);
    els.requestId.textContent = '本地解析（服务不可用）';
  }
  renderParseResult(parsed);
  const conflicts = parsed.variables.filter((v) => store.hasVariable(v.name));
  pendingImport = {
    requestId,
    variables: parsed.variables,
    conflicts: new Map(conflicts.map((v) => [v.name, 'skip'])),
  };
  if (conflicts.length > 0) renderConflicts(conflicts);
  els.importBtn.disabled = parsed.variables.length === 0;
}

function renderParseResult(parsed) {
  const frag = document.createDocumentFragment();
  for (const v of parsed.variables) {
    const div = document.createElement('div');
    div.className = 'var-item';
    div.innerHTML = `<code>${v.name}</code><span class="grow">${v.value}</span><span class="muted">${v.kind}</span>`;
    frag.appendChild(div);
  }
  for (const r of parsed.rejected) {
    const div = document.createElement('div');
    div.className = 'reject-item';
    div.textContent = `已拒绝 ${r.name}: ${r.reason}`;
    frag.appendChild(div);
  }
  for (const w of parsed.warnings || []) {
    const div = document.createElement('div');
    div.className = 'muted';
    div.textContent = `警告: ${w}`;
    frag.appendChild(div);
  }
  els.parseResult.appendChild(frag);
}

// Per-item overwrite confirmation for same-name variables.
function renderConflicts(conflicts) {
  els.conflictList.innerHTML = '';
  for (const v of conflicts) {
    const current = store.variables.get(v.name).value;
    const row = document.createElement('div');
    row.className = 'conflict-item';
    row.innerHTML = `
      <code>${v.name}</code>
      <span class="muted">当前 ${current} → 新值 ${v.value}</span>
      <label><input type="radio" name="cf-${v.name}" value="skip" checked> 保留</label>
      <label><input type="radio" name="cf-${v.name}" value="overwrite"> 覆盖</label>`;
    row.querySelectorAll('input').forEach((input) => {
      input.addEventListener('change', () => {
        pendingImport.conflicts.set(v.name, input.value);
      });
    });
    els.conflictList.appendChild(row);
  }
  els.conflictPanel.hidden = false;
}

async function handleImport() {
  if (!pendingImport) return;
  const accepted = pendingImport.variables.filter(
    (v) => !pendingImport.conflicts.has(v.name)
      || pendingImport.conflicts.get(v.name) === 'overwrite',
  );
  const snapshot = new Map(store.variables);
  const result = store.applyImport(accepted);
  if (!result.ok) {
    // Preview failed: original theme is kept.
    els.importStatus.className = 'error';
    els.importStatus.textContent = `预览失败，已保留原主题: ${result.error}`;
    return;
  }
  if (pendingImport.requestId) {
    try {
      await postJSON('/api/theme-import/commit', { requestId: pendingImport.requestId });
    } catch (err) {
      // Commit failed (cancelled/expired): roll back to original theme.
      store.variables = snapshot;
      renderAll();
      els.importStatus.className = 'error';
      els.importStatus.textContent = `提交失败，已保留原主题: ${err.message}`;
      return;
    }
  }
  els.importStatus.className = 'ok';
  els.importStatus.textContent = `已导入 ${accepted.length} 个变量`;
  els.cancelBtn.disabled = true;
  els.importBtn.disabled = true;
  pendingImport = null;
  renderAll();
}

async function handleCancel() {
  if (!pendingImport || !pendingImport.requestId) return;
  try {
    await postJSON('/api/theme-import/cancel', { requestId: pendingImport.requestId });
    els.importStatus.className = 'muted';
    els.importStatus.textContent = '本次导入已取消';
  } catch (err) {
    els.importStatus.className = 'error';
    els.importStatus.textContent = `取消失败: ${err.message}`;
  }
  els.cancelBtn.disabled = true;
  els.importBtn.disabled = true;
  pendingImport = null;
}

els.parseBtn.addEventListener('click', handleParse);
els.importBtn.addEventListener('click', handleImport);
els.cancelBtn.addEventListener('click', handleCancel);

initTheme();
