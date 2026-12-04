// converter.js —— 前端的 Markdown 预览/语义校验模块。
// 转换引擎（HTML -> Markdown + 丢弃原因）由 Go 接口桩 internal/html2md 提供；
// 本模块只负责把同一份 Markdown 源码安全地渲染为预览，并做语义一致性比对。
// 纯 ESM，不依赖 DOM 即可被 node:test 导入（选择工具在调用时才访问 document）。

export const ENGINE_LABEL = "html2md-go-stub/1.0";

/** 转义 HTML 特殊字符，保证 Markdown 中的原始 HTML/脚本不会在预览中执行。 */
export function escapeHtml(text) {
  return String(text)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

const ALLOWED_SCHEMES = new Set(["http:", "https:", "mailto:", "tel:", "ftp:"]);

/** 链接/图片目标安全校验：只允许常见安全协议与相对路径、锚点。 */
export function safeUrl(raw) {
  const url = String(raw ?? "").trim();
  if (!url) return null;
  const low = url.toLowerCase();
  if (low.startsWith("javascript:") || low.startsWith("vbscript:") || low.startsWith("file:")) return null;
  if (low.startsWith("data:")) {
    // 预览中的图片允许 data:image；链接一律不允许 data:。
    return low.startsWith("data:image/") ? url : null;
  }
  if (url.startsWith("/") || url.startsWith("#") || url.startsWith("?") || url.startsWith(".")) return url;
  const scheme = /^([a-z][a-z0-9+.-]*):/i.exec(url);
  if (scheme) {
    return ALLOWED_SCHEMES.has(scheme[0].toLowerCase()) ? url : null;
  }
  return url;
}

/** 计算字符串中最长的连续反引号长度。 */
function maxBacktickRun(s) {
  let max = 0, cur = 0;
  for (const ch of s) {
    if (ch === "`") { cur += 1; max = Math.max(max, cur); } else { cur = 0; }
  }
  return max;
}

/**
 * 行内 Markdown 渲染。处理顺序：代码 span 占位 -> HTML 转义 ->
 * 反斜杠转义占位 -> 图片/链接 -> 强调/删除线 -> 还原占位。
 * 代码 span 内容永远按字面量输出，不做链接/强调映射。
 */
export function renderInline(input) {
  const placeholders = [];
  const stash = (html) => {
    const key = `\u0000ph${placeholders.length}\u0000`;
    placeholders.push(html);
    return key;
  };

  let text = String(input);

  // 1) 提取行内代码 span（支持自适应反引号围栏与填充空格）。
  text = extractCodeSpans(text, stash);

  // 2) HTML 转义，防止预览注入。
  text = escapeHtml(text);

  // 3) 保护反斜杠转义字符（Go 引擎对字面特殊字符输出 \* 等）。
  text = text.replace(/\\(.)/g, (_m, ch) => stash(escapeHtml(ch)));

  // 4) 强调与删除线（此时字面 * 已被占位保护，只剩真实标记）。
  text = text.replace(/\*\*([^*\n]+?)\*\*/g, (_m, inner) => `<strong>${inner}</strong>`);
  text = text.replace(/(^|[^*])\*([^*\n]+?)\*/g, (_m, pre, inner) => `${pre}<em>${inner}</em>`);
  text = text.replace(/(^|[^_])_([^_\n]+?)_/g, (_m, pre, inner) => `${pre}<em>${inner}</em>`);
  text = text.replace(/~~([^~\n]+?)~~/g, (_m, inner) => `<del>${inner}</del>`);

  // 5) 图片与链接（扫描式，兼容目标中的转义括号；label 已完成行内处理）。
  text = renderImagesAndLinks(text);

  // 6) 硬换行（Go 输出两个尾随空格 + 换行）。
  text = text.replace(/ {2}\n/g, "<br>\n");

  // 7) 还原代码与转义字符占位。
  text = text.replace(/\u0000ph(\d+)\u0000/g, (_m, idx) => placeholders[Number(idx)]);
  return text;
}

function extractCodeSpans(text, stash) {
  let out = "";
  let i = 0;
  while (i < text.length) {
    if (text[i] !== "`") { out += text[i]; i += 1; continue; }
    let run = 0;
    while (text[i + run] === "`") run += 1;
    const open = text.slice(i, i + run);
    const closeRe = new RegExp("`{" + run + "}(?!`)");
    const rest = text.slice(i + run);
    const m = closeRe.exec(rest);
    if (!m) { out += open; i += run; continue; }
    let code = rest.slice(0, m.index);
    // CommonMark：两端各一个填充空格且内容非全空格时去掉一层。
    if (code.startsWith(" ") && code.endsWith(" ") && code.trim() !== "") {
      code = code.slice(1, -1);
    }
    out += stash(`<code>${escapeHtml(code)}</code>`);
    i = i + run + m.index + m[0].length;
  }
  return out;
}

function renderImagesAndLinks(text) {
  let out = "";
  let i = 0;
  while (i < text.length) {
    if (text[i] === "!" && text[i + 1] === "[") {
      const parsed = parseBracket(text, i + 1);
      if (parsed) {
        const url = safeUrl(parsed.dest);
        if (url) {
          out += `<img src="${escapeHtml(url)}" alt="${stripTags(parsed.label)}" loading="lazy">`;
        } else {
          out += `![${parsed.label}](${parsed.dest})`;
        }
        i = parsed.end;
        continue;
      }
    }
    if (text[i] === "[") {
      const parsed = parseBracket(text, i);
      if (parsed) {
        const url = safeUrl(parsed.dest);
        if (url) {
          out += `<a href="${escapeHtml(url)}" target="_blank" rel="noopener noreferrer">${parsed.label}</a>`;
        } else {
          out += `[${parsed.label}](${parsed.dest})`;
        }
        i = parsed.end;
        continue;
      }
    }
    out += text[i];
    i += 1;
  }
  return out;
}

/** 解析 [label](dest)，label 允许嵌套占位；dest 支持 <...> 与反斜杠转义括号。 */
function parseBracket(text, openBracket) {
  let i = openBracket + 1;
  let depth = 1;
  let label = "";
  while (i < text.length) {
    const ch = text[i];
    if (ch === "\\") { label += text.slice(i, i + 2); i += 2; continue; }
    if (ch === "[") { depth += 1; }
    if (ch === "]") {
      depth -= 1;
      if (depth === 0) break;
    }
    label += ch;
    i += 1;
  }
  if (text[i] !== "]") return null;
  i += 1;
  if (text[i] !== "(") return null;
  i += 1;
  let dest = "";
  if (text[i] === "<") {
    const end = text.indexOf(">", i + 1);
    if (end < 0) return null;
    dest = text.slice(i + 1, end);
    i = end + 1;
  } else {
    while (i < text.length && text[i] !== ")") {
      if (text[i] === "\\" && i + 1 < text.length) { dest += text.slice(i, i + 2); i += 2; continue; }
      dest += text[i];
      i += 1;
    }
  }
  if (text[i] !== ")") return null;
  // 去掉目标里的反斜杠转义（\) -> )）。
  dest = dest.replace(/\\(.)/g, "$1").trim();
  return { label, dest, end: i + 1 };
}

function stripTags(s) {
  return String(s).replace(/<[^>]*>/g, "");
}

/* ===================== 块级渲染 ===================== */

/** 把 Go 引擎产出的 Markdown 渲染为安全 HTML（预览专用）。 */
export function renderMarkdownToHtml(md) {
  const lines = String(md ?? "").replace(/\r\n?/g, "\n").split("\n");
  return renderBlocks(lines, 0).html.trim();
}

function isHRLine(line) {
  let dash = 0, star = 0, under = 0;
  for (const ch of line) {
    if (ch === "-") dash += 1;
    else if (ch === "*") star += 1;
    else if (ch === "_") under += 1;
    else if (ch !== " " && ch !== "\t") return false;
  }
  return dash >= 3 || star >= 3 || under >= 3;
}

function isSeparatorLine(line) {
  const cells = splitTableRow(line);
  return cells.length > 0 && cells.every((c) => /^:?-{3,}:?$/.test(c.replace(/\s+/g, "")));
}

function isListMarkerLine(line) {
  return /^\s*([-*+]|\d+[.)])[ \t]+/.test(line);
}

function isBlockStart(line, nextLine) {
  if (/^(\s*)(`{3,}|~{3,})/.test(line)) return true;
  if (/^#{1,6}[ \t]+/.test(line)) return true;
  if (/^\s*>/.test(line)) return true;
  if (isHRLine(line)) return true;
  if (line.includes("|") && nextLine !== undefined && isSeparatorLine(nextLine)) return true;
  if (isListMarkerLine(line)) return true;
  return false;
}

function renderBlocks(lines, start) {
  const out = [];
  let i = start;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) { i += 1; continue; }

    const fence = /^(\s*)(`{3,}|~{3,})(.*)$/.exec(line);
    if (fence) {
      const marker = fence[2][0];
      const run = fence[2].length;
      const lang = (fence[3].trim().split(/\s+/)[0] || "").replace(/[^\w+-]/g, "");
      i += 1;
      const code = [];
      const closeRe = new RegExp("^\\s*" + marker + "{" + run + ",}\\s*$");
      while (i < lines.length && !closeRe.test(lines[i])) { code.push(lines[i]); i += 1; }
      if (i < lines.length) i += 1; // 跳过闭合围栏
      const cls = lang ? ` class="language-${lang}"` : "";
      out.push(`<pre><code${cls}>${escapeHtml(code.join("\n"))}</code></pre>`);
      continue;
    }

    const heading = /^(#{1,6})[ \t]+(.*?)\s*#*\s*$/.exec(line);
    if (heading) {
      const level = heading[1].length;
      out.push(`<h${level}>${renderInline(heading[2])}</h${level}>`);
      i += 1;
      continue;
    }

    if (isHRLine(line)) { out.push("<hr>"); i += 1; continue; }

    if (/^\s*>/.test(line)) {
      const quote = [];
      while (i < lines.length && /^\s*>/.test(lines[i])) {
        quote.push(lines[i].replace(/^\s*>\s?/, ""));
        i += 1;
      }
      out.push(`<blockquote>${renderBlocks(quote, 0).html}</blockquote>`);
      continue;
    }

    if (line.includes("|") && i + 1 < lines.length && isSeparatorLine(lines[i + 1])) {
      const table = renderTable(lines, i);
      out.push(table.html);
      i = table.next;
      continue;
    }

    if (isListMarkerLine(line)) {
      const indent = /^ */.exec(line)[0].length;
      const list = parseList(lines, i, indent);
      out.push(list.html);
      i = list.next;
      continue;
    }

    // 普通段落：收集到空行或下一个块级起点。
    const para = [line];
    i += 1;
    while (i < lines.length && lines[i].trim() !== "" && !isBlockStart(lines[i], lines[i + 1])) {
      para.push(lines[i]);
      i += 1;
    }
    out.push(`<p>${renderInline(para.join("\n"))}</p>`);
  }
  return { html: out.join("\n"), next: i };
}

/** 代码 span 感知的表格行切分：代码内与转义的竖线不作为分隔符。 */
export function splitTableRow(line) {
  let s = String(line).trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|") && !s.endsWith("\\|")) s = s.slice(0, -1);
  const cells = [];
  let cur = "";
  let i = 0;
  while (i < s.length) {
    const ch = s[i];
    if (ch === "\\" && i + 1 < s.length) { cur += s.slice(i, i + 2); i += 2; continue; }
    if (ch === "`") {
      let run = 0;
      while (s[i + run] === "`") run += 1;
      const rest = s.slice(i + run);
      const m = new RegExp("`{" + run + "}(?!`)").exec(rest);
      if (m) {
        const span = s.slice(i, i + run + m.index + m[0].length);
        cur += span;
        i += span.length;
        continue;
      }
    }
    if (ch === "|") { cells.push(cur); cur = ""; i += 1; continue; }
    cur += ch;
    i += 1;
  }
  cells.push(cur);
  return cells.map((c) => c.trim());
}

function alignOf(sepCell) {
  const c = sepCell.replace(/\s+/g, "");
  const left = c.startsWith(":");
  const right = c.endsWith(":");
  if (left && right) return "center";
  if (right) return "right";
  if (left) return "left";
  return "";
}

function renderTable(lines, start) {
  const headerCells = splitTableRow(lines[start]);
  const aligns = splitTableRow(lines[start + 1]).map(alignOf);
  let i = start + 2;
  const rows = [];
  while (i < lines.length && lines[i].trim() !== "" && lines[i].includes("|")) {
    rows.push(splitTableRow(lines[i]));
    i += 1;
  }
  const alignStyle = (idx) => (aligns[idx] ? ` style="text-align:${aligns[idx]}"` : "");
  let html = "<table><thead><tr>";
  headerCells.forEach((c, idx) => { html += `<th${alignStyle(idx)}>${renderInline(c)}</th>`; });
  html += "</tr></thead><tbody>";
  for (const row of rows) {
    html += "<tr>";
    headerCells.forEach((_, idx) => { html += `<td${alignStyle(idx)}>${renderInline(row[idx] ?? "")}</td>`; });
    html += "</tr>";
  }
  html += "</tbody></table>";
  return { html, next: i };
}

function parseList(lines, start, indent) {
  const ordered = /^\s*\d+[.)]/.test(lines[start]);
  const tag = ordered ? "ol" : "ul";
  let html = `<${tag}>`;
  let i = start;
  while (i < lines.length) {
    const line = lines[i];
    if (!line.trim()) { i += 1; continue; }
    const m = /^(\s*)([-*+]|\d+[.)])([ \t]+)(.*)$/.exec(line);
    if (!m) break;
    const ind = m[1].length;
    const lineOrdered = /^\s*\d+[.)]/.test(line);
    if (ind !== indent || lineOrdered !== ordered) break;
    const itemText = m[4];
    i += 1;
    const cont = [];
    while (i < lines.length) {
      const ln = lines[i];
      if (!ln.trim()) {
        let j = i + 1;
        while (j < lines.length && !lines[j].trim()) j += 1;
        if (j < lines.length) {
          const nextInd = /^ */.exec(lines[j])[0].length;
          if (nextInd > ind) { cont.push(""); i += 1; continue; }
        }
        break;
      }
      const lead = /^ */.exec(ln)[0].length;
      if (lead > ind) { cont.push(ln); i += 1; } else break;
    }
    const inner = renderBlocks([itemText, ...cont], 0).html;
    html += `<li>${inner}</li>`;
  }
  html += `</${tag}>`;
  return { html, next: i };
}

/* ===================== 语义一致性校验 ===================== */

/** 去掉代码 span / 围栏代码内容，避免把代码里的链接计入。 */
function stripCodeContent(md) {
  return String(md ?? "")
    .replace(/^(\s*)(`{3,}|~{3,})[^\n]*\n[\s\S]*?^\s*(\2)[ \t]*$/gm, "")
    .replace(/`+[^`\n]*?`+/g, "");
}

/** 统计 Markdown 源码中的关键结构数量，用于和预览 DOM 比对。 */
export function analyzeMarkdown(md) {
  const lines = String(md ?? "").replace(/\r\n?/g, "\n").split("\n");
  let codeBlocks = 0;
  let headings = 0;
  let tables = 0;
  let listItems = 0;
  let inFence = false;
  let fenceMarker = "`";
  let fenceRun = 3;
  for (let i = 0; i < lines.length; i += 1) {
    const line = lines[i];
    const fence = /^(\s*)(`{3,}|~{3,})/.exec(line);
    if (fence) {
      if (!inFence) {
        inFence = true;
        fenceMarker = fence[2][0];
        fenceRun = fence[2].length;
        codeBlocks += 1;
      } else {
        const closeRe = new RegExp("^\\s*" + (fenceMarker === "`" ? "`" : "~") + "{" + fenceRun + ",}\\s*$");
        if (closeRe.test(line)) inFence = false;
      }
      continue;
    }
    if (inFence) continue;
    if (/^#{1,6}[ \t]+/.test(line)) headings += 1;
    if (line.includes("|") && i > 0 && isSeparatorLine(lines[i])) tables += 1;
    if (isListMarkerLine(line)) listItems += 1;
  }
  const prose = stripCodeContent(md);
  const linkMatches = prose.match(/!?\[[^\]\n]*\]\((?:[^()\n]|\\.|\([^)]*\))*\)/g) || [];
  const links = linkMatches.filter((m) => !m.startsWith("!")).length;
  return { codeBlocks, headings, tables, listItems, links };
}

/**
 * 比对 Markdown 结构计数与预览 DOM 计数；全部一致才判定“语义一致”。
 * 在浏览器中传入预览容器；Node 测试可传入轻量 fake 或直接测 analyze。
 */
export function checkPreviewConsistency(md, previewEl) {
  const expected = analyzeMarkdown(md);
  const dom = previewEl
    ? {
        codeBlocks: previewEl.querySelectorAll("pre").length,
        headings: previewEl.querySelectorAll("h1,h2,h3,h4,h5,h6").length,
        tables: previewEl.querySelectorAll("table").length,
        listItems: previewEl.querySelectorAll("li").length,
        links: previewEl.querySelectorAll("a[href]").length,
      }
    : null;
  const keys = ["headings", "codeBlocks", "tables", "listItems", "links"];
  const checks = keys.map((key) => ({
    key,
    markdown: expected[key],
    preview: dom ? dom[key] : null,
    ok: dom ? expected[key] === dom[key] : true,
  }));
  return { ok: checks.every((c) => c.ok), checks, expected, dom };
}

/* ===================== 选择暂存（不改变页面选择） ===================== */

/** 捕获 textarea 当前值与选区；在发起 Go 转换前调用。 */
export function captureSelection(el) {
  if (!el || typeof el.value !== "string") return null;
  return {
    value: el.value,
    start: Number.isInteger(el.selectionStart) ? el.selectionStart : 0,
    end: Number.isInteger(el.selectionEnd) ? el.selectionEnd : 0,
    direction: el.selectionDirection || "none",
    scrollTop: el.scrollTop || 0,
    focused: typeof document !== "undefined" && Boolean(document.activeElement && document.activeElement === el),
    capturedAt: Date.now(),
  };
}

/** 恢复选区与滚动位置；转换请求/渲染完成后按需调用，避免页面选择被重置。 */
export function restoreSelection(el, stash) {
  if (!el || !stash) return false;
  try {
    if (typeof el.setSelectionRange === "function") {
      el.setSelectionRange(stash.start, stash.end, stash.direction);
    }
    el.scrollTop = stash.scrollTop || 0;
    return true;
  } catch {
    return false;
  }
}
