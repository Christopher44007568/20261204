// Client-side CSS theme variable sanitizer.
// Extracts only allowlisted design variables from a local CSS snippet
// and rejects external URLs, script expressions and dangerous values.
// All checks run after comment stripping and escape decoding so
// obfuscation via comments or backslash escapes cannot bypass them.

export const ALLOWED_PREFIXES = [
  '--color-',
  '--space-',
  '--spacing-',
  '--radius-',
  '--font-',
  '--shadow-',
];

const DANGEROUS_PATTERNS = [
  /url\s*\(/i,
  /expression\s*\(/i,
  /javascript\s*:/i,
  /vbscript\s*:/i,
  /@import/i,
  /<\/?script/i,
  /behavior\s*:/i,
  /-moz-binding/i,
  /data\s*:/i,
];

const CUSTOM_PROP_RE = /^--[a-zA-Z][a-zA-Z0-9-]*$/;

// Removes CSS comments. An unterminated comment drops the rest of the
// input so nothing dangerous can hide behind it.
export function stripComments(css) {
  let out = '';
  let i = 0;
  while (i < css.length) {
    if (css[i] === '/' && css[i + 1] === '*') {
      const end = css.indexOf('*/', i + 2);
      if (end < 0) break;
      i = end + 2;
      continue;
    }
    out += css[i];
    i += 1;
  }
  return out;
}

// Resolves CSS backslash escapes (e.g. \75 rl -> url) so obfuscated
// dangerous tokens are still detected.
export function decodeEscapes(input) {
  let out = '';
  let i = 0;
  const isHex = (c) => /[0-9a-fA-F]/.test(c);
  while (i < input.length) {
    if (input[i] !== '\\' || i + 1 >= input.length) {
      out += input[i];
      i += 1;
      continue;
    }
    let j = i + 1;
    if (isHex(input[j])) {
      const start = j;
      while (j < input.length && j - start < 6 && isHex(input[j])) j += 1;
      const code = parseInt(input.slice(start, j), 16);
      if (code > 0 && code <= 0x10ffff) out += String.fromCodePoint(code);
      if (j < input.length && /\s/.test(input[j])) j += 1; // escape terminator
      i = j;
      continue;
    }
    out += input[j];
    i += 2;
  }
  return out;
}

export function isDangerousValue(value) {
  const decoded = decodeEscapes(stripComments(value));
  return DANGEROUS_PATTERNS.some((re) => re.test(decoded));
}

export function isAllowedName(name) {
  if (!CUSTOM_PROP_RE.test(name)) return false;
  return ALLOWED_PREFIXES.some((p) => name.startsWith(p));
}

export function classifyKind(name) {
  if (name.startsWith('--color-')) return 'color';
  if (name.startsWith('--space-') || name.startsWith('--spacing-')) return 'spacing';
  if (name.startsWith('--radius-')) return 'radius';
  return 'other';
}

// Parses a CSS snippet into { variables, rejected, warnings }.
// variables: [{ name, value, kind }]
// rejected:  [{ name, value, reason }]
export function sanitizeCSS(css) {
  const clean = decodeEscapes(stripComments(css));
  const declarations = clean.split(/[;{}]/);
  const variables = [];
  const rejected = [];
  const warnings = [];
  const seen = new Set();
  for (const decl of declarations) {
    const idx = decl.indexOf(':');
    if (idx < 0) continue;
    const name = decl.slice(0, idx).trim();
    const value = decl.slice(idx + 1).trim();
    if (!name.startsWith('--')) {
      if (name && isDangerousValue(`${name}: ${value}`)) {
        warnings.push(`dangerous property ignored: ${name}`);
      }
      continue;
    }
    if (!isAllowedName(name)) {
      rejected.push({ name, value, reason: 'name not in allowlist' });
      continue;
    }
    if (isDangerousValue(value)) {
      rejected.push({ name, value, reason: 'dangerous value rejected' });
      continue;
    }
    if (seen.has(name)) {
      warnings.push(`duplicate variable in snippet: ${name}`);
      continue;
    }
    seen.add(name);
    variables.push({ name, value, kind: classifyKind(name) });
  }
  return { variables, rejected, warnings };
}
