// Live preview rendering: color swatches, spacing bars and demo
// components whose fallback/invalid states come from the store's
// real dependency resolution.

import { parseVarRefs } from './themeStore.js';

// Demo components declare their real variable usages, mirroring how
// their styles actually reference theme variables.
export const DEMO_COMPONENTS = [
  {
    id: 'btn-primary',
    label: '主要按钮',
    style: 'background: var(--color-primary); border-radius: var(--radius-md, 6px);',
    usages: [
      { varName: '--color-primary', fallback: null },
      { varName: '--radius-md', fallback: '6px' },
    ],
    render(state) {
      const bg = resolvedValue(state, '--color-primary');
      const radius = resolvedValue(state, '--radius-md');
      return `<button class="demo-btn" style="background:${bg};border-radius:${radius}">主要按钮</button>`;
    },
  },
  {
    id: 'btn-secondary',
    label: '次要按钮',
    style: 'background: var(--color-primary, #6b7280);',
    usages: [{ varName: '--color-primary', fallback: '#6b7280' }],
    render(state) {
      const bg = resolvedValue(state, '--color-primary');
      return `<button class="demo-btn" style="background:${bg}">次要按钮</button>`;
    },
  },
  {
    id: 'tag-accent',
    label: '强调标签',
    style: 'background: var(--color-accent);',
    usages: [{ varName: '--color-accent', fallback: null }],
    render(state) {
      const bg = resolvedValue(state, '--color-accent');
      return `<span class="demo-tag" style="background:${bg}">强调标签</span>`;
    },
  },
  {
    id: 'card-surface',
    label: '内容卡片',
    style: 'background: var(--color-surface, #fff); padding: var(--space-md, 16px); border-radius: var(--radius-md, 8px);',
    usages: [
      { varName: '--color-surface', fallback: '#ffffff' },
      { varName: '--space-md', fallback: '16px' },
      { varName: '--radius-md', fallback: '8px' },
    ],
    render(state) {
      const bg = resolvedValue(state, '--color-surface');
      const pad = resolvedValue(state, '--space-md');
      const radius = resolvedValue(state, '--radius-md');
      return `<div class="demo-card-box" style="background:${bg};padding:${pad};border-radius:${radius}">卡片内容</div>`;
    },
  },
];

function resolvedValue(state, varName) {
  const entry = state.resolved.find((r) => r.varName === varName);
  if (!entry || entry.status === 'invalid') return 'transparent';
  return entry.value;
}

const STATUS_LABEL = { ok: '正常', fallback: '回退', invalid: '失效' };

export function renderComponents(store, container) {
  container.innerHTML = '';
  for (const comp of DEMO_COMPONENTS) {
    const state = store.computeComponentState(comp.id);
    const card = document.createElement('div');
    card.className = `component-card ${state.status}`;
    card.dataset.componentId = comp.id;
    const demo = state.status === 'invalid'
      ? '<span class="muted">组件失效：依赖变量缺失且无默认值</span>'
      : comp.render(state);
    card.innerHTML = `
      <strong>${comp.label}</strong>
      <span class="badge ${state.status}">${STATUS_LABEL[state.status]}</span>
      <div class="demo">${demo}</div>
      <div class="muted">${comp.style}</div>`;
    container.appendChild(card);
  }
}

export function renderVariables(store, container, onDelete) {
  container.innerHTML = '';
  for (const [name, entry] of store.variables) {
    const item = document.createElement('div');
    item.className = 'var-item';
    const refs = parseVarRefs(entry.value).map((r) => r.name);
    const refNote = refs.length ? ` → 引用 ${refs.join(', ')}` : '';
    item.innerHTML = `
      <code>${name}</code>
      <span class="grow">${entry.value}${refNote}</span>
      <button data-name="${name}">删除</button>`;
    item.querySelector('button').addEventListener('click', () => onDelete(name));
    container.appendChild(item);
  }
}

export function renderColorSwatches(store, container) {
  container.innerHTML = '';
  for (const [name, entry] of store.variables) {
    if (entry.kind !== 'color') continue;
    const res = store.resolveVariable(name);
    const sw = document.createElement('div');
    sw.className = 'swatch';
    sw.innerHTML = `<div class="chip" style="background:${res.ok ? entry.value : 'transparent'}"></div>
      <div>${name.replace('--color-', '')}</div>`;
    container.appendChild(sw);
  }
}

export function renderSpacingBars(store, container) {
  container.innerHTML = '';
  for (const [name, entry] of store.variables) {
    if (entry.kind !== 'spacing') continue;
    const row = document.createElement('div');
    row.className = 'spacing-bar';
    row.innerHTML = `<code>${name}</code>
      <div class="bar" style="width:${entry.value}"></div>
      <span>${entry.value}</span>`;
    container.appendChild(row);
  }
}
