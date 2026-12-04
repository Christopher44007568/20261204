// policy.js — URL 跳转策略验证的纯领域引擎。
// 职责：URL 规范化（不改变匹配语义）、规则组件匹配、命中顺序与重叠裁决、
// 受影响样例集合计算。不依赖 DOM，可直接被 node --test 与浏览器共用。
"use strict";

export const VERDICTS = ["allow", "warn", "block"];

export const VERDICT_META = {
  allow: { label: "允许", cls: "allow", rank: 1 },
  warn: { label: "警告", cls: "warn", rank: 2 },
  block: { label: "阻止", cls: "block", rank: 3 },
};

export const DEFAULT_PORTS = {
  http: "80",
  https: "443",
  ws: "80",
  wss: "443",
  ftp: "21",
};

export const STRATEGY_META = {
  order: { label: "命中顺序（首条生效）" },
  strict: { label: "阻止优先（严格裁决）" },
};

const nowISO = () => new Date().toISOString();

function trim(v) {
  return String(v == null ? "" : v).trim();
}

// 百分号编码的十六进制字母统一为大写（等价规范化，不做解码，避免改变语义）。
function normalizePercentEncoding(s) {
  return s.replace(/%[0-9a-fA-F]{2}/g, (m) => m.toUpperCase());
}

// RFC 3986 5.2.4 remove_dot_segments，输入与输出均以 / 开头的绝对路径。
export function removeDotSegments(path) {
  if (!path) return "/";
  let input = path;
  let output = "";
  const popSegment = () => {
    output = output.replace(/\/?[^/]*$/, "");
  };
  while (input.length > 0) {
    if (input.startsWith("../")) {
      input = input.slice(3);
    } else if (input.startsWith("./")) {
      input = input.slice(2);
    } else if (input.startsWith("/./")) {
      input = "/" + input.slice(3);
    } else if (input === "/.") {
      input = "/";
    } else if (input.startsWith("/../")) {
      input = "/" + input.slice(4);
      popSegment();
    } else if (input === "/..") {
      input = "/";
      popSegment();
    } else if (input === "." || input === "..") {
      input = "";
    } else {
      const m = /^\/?[^/]*/.exec(input);
      const seg = m ? m[0] : input;
      output += seg;
      input = input.slice(seg.length);
    }
  }
  return output === "" ? "/" : output;
}

// 从完整跳转 URL 文本中拆分五个组件（不做 WHATWG 解码，保留原始百分号形式）。
export function parseURLText(text) {
  const raw = trim(text);
  if (!raw) return null;
  const m = /^([a-zA-Z][a-zA-Z0-9+.-]*):\/\/(?:([^@/?#]*)@)?(\[[^\]]+\]|[^:/?#]*)(?::(\d+))?([/?#][^?#]*(?:\?[^#]*)?(?:#.*)?)?/.exec(raw);
  if (!m) {
    // 没有协议时，按“协议留空 + 主机开头”的组件串尝试。
    const m2 = /^(?:([^@/?#]*)@)?(\[[^\]]+\]|[^:/?#]*)(?::(\d+))?([/?#][^?#]*(?:\?[^#]*)?)?/.exec(raw);
    if (!m2) return null;
    return {
      scheme: "",
      userinfo: m2[1] || "",
      host: m2[2] || "",
      port: m2[3] || "",
      path: m2[4] || "/",
    };
  }
  return {
    scheme: m[1] || "",
    userinfo: m[2] || "",
    host: m[3] || "",
    port: m[4] || "",
    path: m[5] || "/",
  };
}

// 规范化五个组件，返回匹配所用的规范部件与规范化说明。
export function normalizeInput(input) {
  const src = input && typeof input === "object" ? input : parseURLText(input) || {};
  const notes = [];

  const rawScheme = trim(src.scheme);
  let scheme = rawScheme.toLowerCase().replace(/:+$/, "");
  if (rawScheme && rawScheme !== scheme) {
    const schemeNotes = [];
    if (rawScheme !== rawScheme.toLowerCase()) schemeNotes.push("协议小写化");
    if (/:+$/.test(rawScheme)) schemeNotes.push("去除协议尾部冒号");
    notes.push(schemeNotes.join("、"));
  }

  const hostRaw = trim(src.host);
  let host = hostRaw.toLowerCase();
  if (host.startsWith("[") && host.endsWith("]")) {
    host = "[" + host.slice(1, -1).toLowerCase() + "]";
  } else if (host.length > 1 && host.endsWith(".")) {
    host = host.slice(0, -1);
    notes.push("去除主机末尾根点");
  }
  if (hostRaw !== hostRaw.toLowerCase()) {
    notes.push("主机名小写化");
  }

  let port = trim(src.port);
  if (/^\d+$/.test(port)) {
    const numeric = String(Number(port));
    if (numeric !== port) notes.push("端口去除前导零");
    port = numeric;
  }

  let userinfo = normalizePercentEncoding(trim(src.userinfo));
  const rawUser = trim(src.userinfo);
  if (rawUser && userinfo !== rawUser) notes.push("用户信息百分号编码规范化");
  // 用户信息可能被误填成 user@host：只保留最后一个 @ 之前的部分。
  if (userinfo.includes("@")) {
    userinfo = userinfo.slice(0, userinfo.lastIndexOf("@"));
    notes.push("用户信息剔除误入的主机段");
  }
  const username = userinfo.includes(":") ? userinfo.slice(0, userinfo.indexOf(":")) : userinfo;

  let pathField = trim(src.path) || "/";
  let pathname = pathField;
  let query = "";
  const qIndex = pathField.indexOf("?");
  if (qIndex >= 0) {
    pathname = pathField.slice(0, qIndex);
    query = pathField.slice(qIndex);
  }
  const hashIndex = pathname.indexOf("#");
  if (hashIndex >= 0) {
    query += pathname.slice(hashIndex);
    pathname = pathname.slice(0, hashIndex);
  }
  if (!pathname.startsWith("/")) {
    pathname = "/" + pathname;
    notes.push("路径补全根前缀 /");
  }
  const beforeDot = pathname;
  pathname = removeDotSegments(pathname);
  if (beforeDot !== pathname) notes.push("路径点段（. / ..）归一");
  pathname = normalizePercentEncoding(pathname);

  // 默认端口从规范 URL 中省略，但匹配时通过 effectivePort 还原语义。
  let canonicalPort = port;
  const defaultPort = DEFAULT_PORTS[scheme];
  if (port && defaultPort && port === defaultPort) {
    canonicalPort = "";
    notes.push(`移除${scheme}默认端口 :${port}`);
  }
  const effectivePort = canonicalPort || defaultPort || "";

  const canonical =
    (scheme ? scheme + "://" : "") +
    (userinfo ? userinfo + "@" : "") +
    host +
    (canonicalPort ? ":" + canonicalPort : "") +
    pathname +
    query;

  return {
    scheme,
    host,
    port: canonicalPort,
    effectivePort,
    userinfo,
    username,
    pathname,
    query,
    canonical,
    notes,
    normalizedAt: nowISO(),
  };
}

function splitList(v) {
  return String(v == null ? "" : v)
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

function globToRegExp(glob) {
  const escaped = glob.replace(/[.+^${}()|[\]\\]/g, "\\$&").replace(/\*/g, ".*");
  return new RegExp("^" + escaped + "$", "i");
}

// 协议：空 / * / any 为通配；支持逗号列表（大小写不敏感）。
export function schemeMatches(pattern, norm) {
  const v = trim(pattern).toLowerCase().replace(/:+$/, "");
  if (!v || v === "*" || v === "any") return true;
  return splitList(v).some((item) => item.replace(/:+$/, "") === norm.scheme);
}

// 主机：精确、`*.example.com` 子域（含 apex）、`*suffix`、`*` 通配、glob 与 `/正则/`。
export function hostMatches(pattern, host) {
  const raw = trim(pattern);
  if (!raw || raw === "*" || raw.toLowerCase() === "any") return true;
  return splitList(raw).some((entryRaw) => {
    const p = entryRaw.trim().toLowerCase().replace(/\.$/, "");
    const h = host.toLowerCase().replace(/\.$/, "");
    if (!p || p === "*") return true;
    if (p.startsWith("*.")) {
      const base = p.slice(2);
      return h === base || h.endsWith("." + base);
    }
    if (p.startsWith("/") && p.endsWith("/") && p.length > 2) {
      return new RegExp(p.slice(1, -1), "i").test(h);
    }
    if (p.includes("*")) return globToRegExp(p).test(h);
    return p === h;
  });
}

// 端口：通配、精确、逗号列表、`8000-8099` 区间；对默认端口做语义还原。
export function portMatches(pattern, norm) {
  const v = trim(pattern);
  if (!v || v === "*" || v.toLowerCase() === "any") return true;
  const eff = norm.effectivePort || "";
  return splitList(v).some((part) => {
    const range = /^(\d+)-(\d+)$/.exec(part);
    if (range) {
      if (eff === "") return false;
      const n = Number(eff);
      return n >= Number(range[1]) && n <= Number(range[2]);
    }
    if (eff !== "" && Number(part) === Number(eff)) return true;
    return part === eff;
  });
}

// 用户信息：any 不限制；none 必须无；present 必须有；否则按用户名/完整 userinfo 精确匹配。
export function userinfoMatches(pattern, mode, norm) {
  const v = trim(pattern);
  const m = (mode || "any").toLowerCase();
  if (m === "none") return norm.userinfo === "";
  if (m === "present") return norm.userinfo !== "";
  if (!v || v === "*" || v.toLowerCase() === "any") return true;
  const want = normalizePercentEncoding(v).toLowerCase();
  return (
    norm.userinfo.toLowerCase() === want ||
    norm.username.toLowerCase() === want
  );
}

// 路径：空/* 任意；`/dir/*` 前缀；含 * 的 glob；`/regex/`；否则精确相等。
export function pathMatches(pattern, pathname) {
  const p = trim(pattern);
  if (!p || p === "*") return true;
  if (p.startsWith("/") && p.endsWith("/") && p.length > 2 && !p.includes("*")) {
    try {
      return new RegExp(p.slice(1, -1)).test(pathname);
    } catch {
      return false;
    }
  }
  if (p.endsWith("*")) return pathname.startsWith(p.slice(0, -1));
  if (p.includes("*")) return globToRegExp(p).test(pathname);
  return p === pathname;
}

const FIELD_LABELS = {
  scheme: "协议",
  host: "主机",
  port: "端口",
  userinfo: "用户信息",
  path: "路径",
};

// 评估单条规则是否命中规范化部件，返回每个组件的匹配明细。
export function ruleMatches(rule, norm) {
  const m = rule.match || {};
  const checks = [
    {
      field: "scheme",
      expected: m.scheme || "*",
      actual: norm.scheme || "(空)",
      ok: schemeMatches(m.scheme, norm),
    },
    {
      field: "host",
      expected: m.host || "*",
      actual: norm.host || "(空)",
      ok: hostMatches(m.host, norm.host),
    },
    {
      field: "port",
      expected: m.port || "*",
      actual: norm.effectivePort || "(默认)",
      ok: portMatches(m.port, norm),
    },
    {
      field: "userinfo",
      expected: m.userinfoMode === "none" ? "无" : m.userinfoMode === "present" ? "任意" : m.userinfo || "*",
      actual: norm.userinfo || "(无)",
      ok: userinfoMatches(m.userinfo, m.userinfoMode, norm),
    },
    {
      field: "path",
      expected: m.path || "*",
      actual: norm.pathname,
      ok: pathMatches(m.path, norm.pathname),
    },
  ];
  return { ok: checks.every((c) => c.ok), checks };
}

// 规则的评估顺序：priority 升序，其次 createdAt / id，与界面列表顺序一致。
export function orderedRules(rules) {
  return [...rules]
    .filter((r) => r.enabled !== false)
    .sort((a, b) => {
      const pa = Number.isFinite(Number(a.priority)) ? Number(a.priority) : 100;
      const pb = Number.isFinite(Number(b.priority)) ? Number(b.priority) : 100;
      if (pa !== pb) return pa - pb;
      return String(a.createdAt || a.id).localeCompare(String(b.createdAt || b.id));
    });
}

// 对单个样例执行：先规范化，再按顺序匹配全部启用规则，收集命中顺序并裁决最终结果。
export function evaluateSample(sample, rules, strategy = "order", defaultAction = "allow") {
  const input = sample.input || sample;
  const norm = normalizeInput(input);
  const hits = [];
  const order = orderedRules(rules);
  order.forEach((rule, index) => {
    const matched = ruleMatches(rule, norm);
    if (matched.ok) {
      hits.push({
        ruleId: rule.id,
        ruleName: rule.name,
        action: rule.action,
        priority: Number(rule.priority) || 100,
        orderIndex: hits.length,
        evalIndex: index,
        checks: matched.checks,
      });
    }
  });

  let final;
  let strict;
  if (hits.length === 0) {
    final = {
      verdict: VERDICTS.includes(defaultAction) ? defaultAction : "allow",
      ruleId: null,
      ruleName: null,
      reason: `没有规则命中，按未命中默认动作「${VERDICT_META[defaultAction]?.label || "允许"}」处理`,
      defaulted: true,
    };
    strict = { ...final };
  } else {
    const first = hits[0];
    final = {
      verdict: first.action,
      ruleId: first.ruleId,
      ruleName: first.ruleName,
      reason: `命中顺序第 1 条「${first.ruleName}」（${VERDICT_META[first.action].label}）按顺序首条生效`,
      defaulted: false,
    };
    const strictWinner = hits.reduce((best, h) =>
      VERDICT_META[h.action].rank > VERDICT_META[best.action].rank ? h : best, hits[0]);
    strict = {
      verdict: strictWinner.action,
      ruleId: strictWinner.ruleId,
      ruleName: strictWinner.ruleName,
      reason: `阻止优先策略下，动作强度最高的命中规则「${strictWinner.ruleName}」生效`,
      defaulted: false,
    };
    if (strategy === "strict") final = { ...strict, reason: strict.reason };
  }

  return {
    sampleId: sample.id,
    label: sample.label || "",
    strategy,
    defaultAction,
    normalized: norm,
    hits,
    final,
    strict,
    evaluatedAt: nowISO(),
  };
}

export function evaluateAll(samples, rules, strategy, defaultAction) {
  const out = {};
  for (const s of samples) out[s.id] = evaluateSample(s, rules, strategy, defaultAction);
  return out;
}

// 禁用/启用某条规则后，找出判定可能变化的样例：
// 禁用时 = 当前命中链包含该规则的样例；启用时 = 按新规则实际会命中的样例。
export function findAffectedSamples(samples, rule, currentResults, enabling) {
  return samples.filter((s) => {
    if (enabling) {
      const norm = normalizeInput(s.input || s);
      return ruleMatches(rule, norm).ok;
    }
    const r = currentResults[s.id];
    return !!r && r.hits.some((h) => h.ruleId === rule.id);
  });
}

// ---------- 演示数据：覆盖规范化等价、规则重叠、三种动作 ----------

export function seedRules() {
  const base = [
    {
      id: "r-danger-user",
      name: "阻止：携带危险用户信息",
      enabled: true,
      action: "block",
      priority: 5,
      createdAt: "2026-12-04T08:00:00.000Z",
      match: { scheme: "*", host: "*", port: "*", userinfoMode: "exact", userinfo: "evil", path: "*" },
      note: "用户信息中出现 evil 用户名时直接阻止。",
    },
    {
      id: "r-admin-block",
      name: "阻止：管理后台路径",
      enabled: true,
      action: "block",
      priority: 10,
      createdAt: "2026-12-04T08:01:00.000Z",
      match: { scheme: "*", host: "admin.example.com", port: "*", userinfoMode: "any", userinfo: "", path: "/admin/*" },
      note: "admin.example.com 下的 /admin/ 路径一律阻止。",
    },
    {
      id: "r-local-allow",
      name: "允许：本地联调端口",
      enabled: true,
      action: "allow",
      priority: 15,
      createdAt: "2026-12-04T08:02:00.000Z",
      match: { scheme: "*", host: "localhost,127.0.0.1", port: "3000,5173,8080,8791", userinfoMode: "any", userinfo: "", path: "*" },
      note: "Go 请求代理与本地前端联调端口放行。",
    },
    {
      id: "r-http-warn",
      name: "警告：明文 HTTP 跳转",
      enabled: true,
      action: "warn",
      priority: 20,
      createdAt: "2026-12-04T08:03:00.000Z",
      match: { scheme: "http", host: "*", port: "*", userinfoMode: "any", userinfo: "", path: "*" },
      note: "明文协议仅警告，不直接阻断。",
    },
    {
      id: "r-example-https-allow",
      name: "允许：官方 HTTPS 站点",
      enabled: true,
      action: "allow",
      priority: 30,
      createdAt: "2026-12-04T08:04:00.000Z",
      match: { scheme: "https", host: "*.example.com", port: "*", userinfoMode: "any", userinfo: "", path: "*" },
      note: "example.com 及其子域的 HTTPS 跳转放行；与阻止规则重叠时按顺序裁决。",
    },
    {
      id: "r-old-archive-warn",
      name: "警告：旧归档域名",
      enabled: false,
      action: "warn",
      priority: 40,
      createdAt: "2026-12-04T08:05:00.000Z",
      match: { scheme: "*", host: "archive.old-example.test", port: "*", userinfoMode: "any", userinfo: "", path: "*" },
      note: "默认停用：用于演示禁用规则后只重算受影响样例。",
    },
  ];
  return base;
}

export function seedSamples() {
  return [
    {
      id: "s-doc-normal",
      label: "官方文档 · 规范写法",
      input: { scheme: "https", host: "docs.example.com", port: "443", userinfo: "", path: "/guide/intro" },
    },
    {
      id: "s-doc-equiv",
      label: "官方文档 · 等价写法",
      input: { scheme: "HTTPS", host: "DOCS.EXAMPLE.COM.", port: "443", userinfo: "", path: "/guide/intro/../intro" },
    },
    {
      id: "s-admin-overlap",
      label: "后台路径 · 规则重叠",
      input: { scheme: "https", host: "admin.example.com", port: "", userinfo: "", path: "/admin/users?page=1" },
    },
    {
      id: "s-http-plain",
      label: "明文旧页 · HTTP",
      input: { scheme: "http", host: "example.com", port: "80", userinfo: "", path: "/old-page" },
    },
    {
      id: "s-danger-user",
      label: "危险用户信息 · 重叠",
      input: { scheme: "https", host: "docs.example.com", port: "", userinfo: "evil", path: "/secret" },
    },
    {
      id: "s-local-proxy",
      label: "本地代理回流 · 端口重叠",
      input: { scheme: "http", host: "localhost", port: "8791", userinfo: "", path: "/api/proxy/upstream/callback" },
    },
    {
      id: "s-archive-disabled-rule",
      label: "旧归档域名 · 停用规则",
      input: { scheme: "http", host: "archive.old-example.test", port: "", userinfo: "", path: "/index.html" },
    },
  ];
}

// 内置导入示例包：包含与现有规则的 id/名称冲突，供“逐项确认”流程演示。
export function sampleImportPackage() {
  return {
    version: 1,
    exportedAt: "2026-12-04T09:00:00.000Z",
    rules: [
      {
        id: "r-admin-block",
        name: "阻止：管理后台路径",
        enabled: true,
        action: "block",
        priority: 10,
        match: { scheme: "https", host: "admin.example.com", port: "*", userinfoMode: "any", userinfo: "", path: "/admin/*" },
        note: "导入版：仅 HTTPS 且覆盖 /admin/ 全部子路径。",
      },
      {
        id: "r-audit-readonly",
        name: "允许：审计只读区",
        enabled: true,
        action: "allow",
        priority: 12,
        match: { scheme: "https", host: "audit.example.com", port: "443", userinfoMode: "any", userinfo: "", path: "/read/*" },
        note: "导入新增规则。",
      },
      {
        id: "r-http-warn-import",
        name: "警告：明文 HTTP 跳转",
        enabled: true,
        action: "warn",
        priority: 21,
        match: { scheme: "http", host: "*.example.com", port: "*", userinfoMode: "any", userinfo: "", path: "*" },
        note: "与现有规则同名但 id 不同，属于名称冲突。",
      },
      {
        id: "r-login-block",
        name: "阻止：登录端点",
        enabled: true,
        action: "block",
        priority: 8,
        match: { scheme: "*", host: "*.example.com", port: "*", userinfoMode: "any", userinfo: "", path: "/login*" },
        note: "导入新增规则，与多条 example.com 规则形成新的重叠。",
      },
    ],
  };
}
