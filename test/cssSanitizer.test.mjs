import test from 'node:test';
import assert from 'node:assert/strict';
import {
  sanitizeCSS,
  stripComments,
  decodeEscapes,
  isDangerousValue,
} from '../web/js/cssSanitizer.js';

test('extracts allowlisted design variables', () => {
  const { variables, rejected } = sanitizeCSS(
    ':root { --color-primary: #fff; --space-md: 16px; --radius-sm: 4px; }',
  );
  assert.deepEqual(variables.map((v) => v.name), [
    '--color-primary',
    '--space-md',
    '--radius-sm',
  ]);
  assert.equal(rejected.length, 0);
});

test('rejects variables outside the allowlist', () => {
  const { variables, rejected } = sanitizeCSS('--evil-x: 1px; --color-ok: red;');
  assert.deepEqual(variables.map((v) => v.name), ['--color-ok']);
  assert.equal(rejected.length, 1);
  assert.equal(rejected[0].name, '--evil-x');
});

test('rejects external urls and script expressions', () => {
  const css = [
    '--color-a: url(https://evil.example/x.css);',
    '--color-b: expression(alert(1));',
    '--color-c: javascript:alert(1);',
    '--color-d: url(data:text/css,body{});',
  ].join(' ');
  const { variables, rejected } = sanitizeCSS(css);
  assert.equal(variables.length, 0);
  assert.equal(rejected.length, 4);
});

test('comments cannot smuggle dangerous values', () => {
  const css = '--color-a: #fff /* comment */ ; --color-b: red;/* unterminated url( http://x';
  const { variables, rejected } = sanitizeCSS(css);
  assert.deepEqual(variables.map((v) => v.name), ['--color-a', '--color-b']);
  // The unterminated comment swallows the rest; nothing dangerous leaks.
  assert.equal(rejected.length, 0);
});

test('escape obfuscation is decoded before checks', () => {
  assert.equal(decodeEscapes('\\75 rl(\\68 ttps://x)'), 'url(https://x)');
  assert.equal(isDangerousValue('\\75 rl(https://evil)'), true);
  assert.equal(isDangerousValue('\\65 xpression(alert(1))'), true);
  const { variables, rejected } = sanitizeCSS('--color-a: \\75 rl(https://evil);');
  assert.equal(variables.length, 0);
  assert.equal(rejected.length, 1);
});

test('stripComments drops unterminated tails', () => {
  assert.equal(stripComments('a/*x*/b'), 'ab');
  assert.equal(stripComments('a/* never closed url('), 'a');
});

test('duplicate variables in one snippet warn and keep the first', () => {
  const { variables, warnings } = sanitizeCSS('--color-a: red; --color-a: blue;');
  assert.equal(variables.length, 1);
  assert.equal(variables[0].value, 'red');
  assert.equal(warnings.length, 1);
});
