// schema.mjs — minimal JSON-Schema-subset validator plus sample
// compatibility checks. Pure logic, no DOM, shared by the browser app
// and the Node test suite.

export const SCHEMA_DIALECT = 'ipb-schema/1';

export class SchemaParseError extends Error {}

// Parse a user-edited schema document. The editor may contain either a raw
// JSON Schema object or a wrapper { version, schema }.
export function parseSchemaText(text, label = 'Schema') {
  let doc;
  try {
    doc = JSON.parse(text);
  } catch (err) {
    throw new SchemaParseError(`${label} 不是合法 JSON：${err.message}`);
  }
  if (!doc || typeof doc !== 'object' || Array.isArray(doc)) {
    throw new SchemaParseError(`${label} 必须是 JSON 对象`);
  }
  const schema = doc.schema && typeof doc.schema === 'object' ? doc.schema : doc;
  if (!schema || typeof schema !== 'object' || Array.isArray(schema)) {
    throw new SchemaParseError(`${label} 缺少 schema 对象`);
  }
  if (schema.type !== 'object') {
    throw new SchemaParseError(`${label} 顶层 type 必须是 "object"（校验消息 payload）`);
  }
  return { schema, version: typeof doc.version === 'string' ? doc.version : null };
}

function typeMatches(value, type) {
  switch (type) {
    case 'string':
      return typeof value === 'string';
    case 'number':
      return typeof value === 'number' && Number.isFinite(value);
    case 'integer':
      return typeof value === 'number' && Number.isInteger(value);
    case 'boolean':
      return typeof value === 'boolean';
    case 'object':
      return value !== null && typeof value === 'object' && !Array.isArray(value);
    case 'array':
      return Array.isArray(value);
    case 'null':
      return value === null;
    default:
      return true;
  }
}

// Validate value against a JSON-Schema subset. Returns a list of errors:
// [{ path, message }]. An empty list means valid.
export function validateValue(schema, value, path = '$') {
  const errors = [];
  if (!schema || typeof schema !== 'object') return errors;

  if (Array.isArray(schema.enum) && !schema.enum.some((item) => JSON.stringify(item) === JSON.stringify(value))) {
    errors.push({ path, message: `值不在允许的枚举范围内：${JSON.stringify(value)}` });
  }

  if (schema.type && !typeMatches(value, schema.type)) {
    errors.push({ path, message: `类型应为 ${schema.type}，实际为 ${Array.isArray(value) ? 'array' : value === null ? 'null' : typeof value}` });
    return errors;
  }

  if (typeof schema.minimum === 'number' && typeof value === 'number' && value < schema.minimum) {
    errors.push({ path, message: `数值小于 minimum=${schema.minimum}` });
  }
  if (typeof schema.maximum === 'number' && typeof value === 'number' && value > schema.maximum) {
    errors.push({ path, message: `数值大于 maximum=${schema.maximum}` });
  }
  if (typeof schema.minLength === 'number' && typeof value === 'string' && value.length < schema.minLength) {
    errors.push({ path, message: `字符串长度小于 minLength=${schema.minLength}` });
  }

  if (schema.type === 'object' && value !== null && typeof value === 'object' && !Array.isArray(value)) {
    for (const key of schema.required ?? []) {
      if (!(key in value) || value[key] === undefined) {
        errors.push({ path: `${path}.${key}`, message: `缺少必填字段 "${key}"` });
      }
    }
    const props = schema.properties ?? {};
    for (const [key, childSchema] of Object.entries(props)) {
      if (key in value && value[key] !== undefined) {
        errors.push(...validateValue(childSchema, value[key], `${path}.${key}`));
      }
    }
    if (schema.additionalProperties === false) {
      for (const key of Object.keys(value)) {
        if (!(key in props)) {
          errors.push({ path: `${path}.${key}`, message: `存在未声明字段 "${key}"（additionalProperties=false）` });
        }
      }
    }
  }

  if (schema.type === 'array' && Array.isArray(value) && schema.items) {
    value.forEach((item, index) => {
      errors.push(...validateValue(schema.items, item, `${path}[${index}]`));
    });
  }

  return errors;
}

// Run one captured sample against the currently active schema of its
// direction. This is the compatibility gate used after every schema change.
export function checkSampleCompatibility(sample, schemas) {
  const schema = sample.direction === 'request' ? schemas.requestSchema : schemas.responseSchema;
  if (!schema) {
    return { status: 'unchecked', reasons: ['当前方向未定义 Schema'], errors: [] };
  }
  const errors = validateValue(schema, sample.payload ?? {});
  if (errors.length === 0) {
    return {
      status: 'compatible',
      reasons: [`与当前${sample.direction === 'request' ? '请求' : '响应'}Schema 兼容`],
      errors: [],
    };
  }
  return {
    status: 'incompatible',
    reasons: errors.map((e) => `${e.path}：${e.message}`),
    errors,
  };
}

export function summarizeCompatibility(results) {
  const total = results.length;
  const compatible = results.filter((r) => r.status === 'compatible').length;
  const incompatible = results.filter((r) => r.status === 'incompatible').length;
  const unchecked = total - compatible - incompatible;
  return { total, compatible, incompatible, unchecked };
}
