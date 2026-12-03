import test from 'node:test';
import assert from 'node:assert/strict';
import { ThemeStore, parseVarRefs } from '../web/js/themeStore.js';

function makeStore() {
  const store = new ThemeStore();
  store.setVariable('--color-primary', '#4f46e5', 'color');
  store.setVariable('--color-accent', 'var(--color-primary)', 'color');
  store.setVariable('--space-md', '16px', 'spacing');
  store.registerComponent('a', 'A', [{ varName: '--color-primary', fallback: null }]);
  store.registerComponent('b', 'B', [{ varName: '--color-primary', fallback: '#000' }]);
  store.registerComponent('c', 'C', [{ varName: '--color-accent', fallback: null }]);
  store.registerComponent('d', 'D', [{ varName: '--space-md', fallback: null }]);
  store.recompute(['--color-primary', '--color-accent', '--space-md']);
  return store;
}

test('parseVarRefs handles fallbacks and nesting', () => {
  assert.deepEqual(parseVarRefs('var(--a)'), [{ name: '--a', fallback: null }]);
  assert.deepEqual(parseVarRefs('var(--a, var(--b, red))'), [
    { name: '--a', fallback: 'var(--b, red)' },
  ]);
});

test('deleting a variable invalidates only dependents without defaults', () => {
  const store = makeStore();
  const { affected } = store.deleteVariable('--color-primary');
  const byId = Object.fromEntries(affected.map((s) => [s.id, s.status]));
  assert.equal(byId.a, 'invalid');
  assert.equal(byId.b, 'fallback');
  assert.equal(byId.c, 'invalid');
  assert.equal(byId.d, undefined);
  assert.equal(store.computeComponentState('d').status, 'ok');
});

test('recompute scope shrinks to actual changes', () => {
  const store = makeStore();
  const changed = store.recompute(['--space-md']);
  assert.deepEqual(changed.map((s) => s.id), []);
  store.setVariable('--space-md', '24px', 'spacing');
  const changed2 = store.recompute(['--space-md']);
  assert.deepEqual(changed2.map((s) => s.id), []);
  const gone = store.deleteVariable('--space-md');
  assert.deepEqual(gone.affected.map((s) => s.id), ['d']);
});

test('dependent variable chain reports invalidated variables', () => {
  const store = makeStore();
  const { invalidatedVariables } = store.deleteVariable('--color-primary');
  assert.deepEqual(invalidatedVariables, ['--color-accent']);
});

test('failed preview keeps the original theme', () => {
  const store = makeStore();
  const before = new Map(store.variables);
  const result = store.applyImport([
    { name: '--color-primary', value: '#000', kind: 'color' },
    { name: '--color-new', value: 'var(--missing-var)', kind: 'color' },
  ]);
  assert.equal(result.ok, false);
  assert.deepEqual(store.variables, before);
});

test('successful import applies and recomputes affected components', () => {
  const store = makeStore();
  const result = store.applyImport([
    { name: '--color-primary', value: '#111111', kind: 'color' },
  ]);
  assert.equal(result.ok, true);
  assert.equal(store.variables.get('--color-primary').value, '#111111');
});
