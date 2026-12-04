/* 内容清洗与差异引擎：稳定节点路径、清洗规则、差异记录、子树重算。 */
"use strict";

const Engine = (() => {
  const ALLOWED_TAGS = new Set([
    "h1", "h2", "h3", "h4", "h5", "h6", "p", "div", "span", "b", "i",
    "em", "strong", "u", "s", "ul", "ol", "li", "a", "img", "br", "hr",
    "blockquote", "code", "pre", "table", "thead", "tbody", "tr", "td",
    "th", "section", "article", "figure", "figcaption",
  ]);
  const GLOBAL_ATTRS = new Set(["class", "title"]);
  const TAG_ATTRS = {
    a: new Set(["href", "target", "rel"]),
    img: new Set(["src", "alt", "width", "height"]),
  };
  const SAFE_URL = /^(https?:\/\/|mailto:|\/|#)/i;

  let seq = 0;
  const nextId = () => "d" + ++seq;

  function parseHTML(html) {
    const doc = new DOMParser().parseFromString(
      `<!doctype html><html><body>${html}</body></html>`, "text/html");
    return doc.body;
  }

  // 稳定节点路径：tag[在同级同名元素中的序号]，文本节点不参与。
  function segmentOf(el) {
    const tag = el.tagName.toLowerCase();
    let idx = 1;
    for (let s = el.previousElementSibling; s; s = s.previousElementSibling) {
      if (s.tagName.toLowerCase() === tag) idx++;
    }
    return `${tag}[${idx}]`;
  }

  function pathOf(el) {
    const segs = [];
    for (let n = el; n && n.tagName && n.tagName !== "BODY"; n = n.parentElement) {
      segs.unshift(segmentOf(n));
    }
    return "/" + segs.join("/");
  }

  function childPath(parentPath, el) {
    const seg = segmentOf(el);
    return (parentPath === "/" ? "" : parentPath) + "/" + seg;
  }

  function splitPath(path) {
    return path.split("/").filter(Boolean);
  }

  // 比较两个路径在原树中的先后（用于恢复节点时定位插入点）。
  function comparePaths(a, b) {
    const sa = splitPath(a), sb = splitPath(b);
    for (let i = 0; i < Math.min(sa.length, sb.length); i++) {
      if (sa[i] === sb[i]) continue;
      const pa = /^(.*)\[(\d+)\]$/.exec(sa[i]);
      const pb = /^(.*)\[(\d+)\]$/.exec(sb[i]);
      if (pa[1] !== pb[1]) return pa[1] < pb[1] ? -1 : 1;
      return Number(pa[2]) - Number(pb[2]);
    }
    return sa.length - sb.length;
  }

  function makeDiff(type, path, parentPath, tag, reason, detail) {
    const d = {
      id: nextId(), type, path, parentPath, tag, reason,
      detail: detail || {}, status: "pending",
    };
    d.key = `${type}|${path}|${detail && detail.attr ? detail.attr : ""}`;
    return d;
  }

  function sanitizeAttrs(srcEl, outEl, path, parentPath, diffs) {
    const tag = srcEl.tagName.toLowerCase();
    for (const attr of Array.from(srcEl.attributes)) {
      const name = attr.name.toLowerCase();
      const value = attr.value;
      const drop = (type, reason, newValue) => diffs.push(
        makeDiff(type, path, parentPath, tag, reason,
          { attr: name, oldValue: value, newValue: newValue ?? null }));
      if (name.startsWith("on")) {
        drop("rewritten-attr", "事件处理器属性被移除");
        continue;
      }
      if (name === "style") {
        drop("rewritten-attr", "内联样式被清除");
        continue;
      }
      const allowed = GLOBAL_ATTRS.has(name) ||
        (TAG_ATTRS[tag] && TAG_ATTRS[tag].has(name));
      if (!allowed) {
        drop("rewritten-attr", `属性 ${name} 不在白名单，已移除`);
        continue;
      }
      if ((tag === "a" && name === "href") || (tag === "img" && name === "src")) {
        if (!SAFE_URL.test(value)) {
          drop("blocked-link", `链接协议被拦截：${value.slice(0, 40)}`);
          continue;
        }
        if (/^http:\/\//i.test(value)) {
          const upgraded = "https://" + value.slice(7);
          drop("rewritten-attr", "链接已升级为 https", upgraded);
          outEl.setAttribute(name, upgraded);
          continue;
        }
      }
      outEl.setAttribute(name, value);
    }
  }

  // 清洗单个元素及其后代；path 是该元素在原树中的稳定路径。
  // 返回清洗后的元素（未挂载），差异推入 diffs，pathMap 记录 工作元素→原路径。
  function sanitizeElement(srcEl, path, parentPath, diffs, pathMap) {
    const tag = srcEl.tagName.toLowerCase();
    if (!ALLOWED_TAGS.has(tag)) {
      diffs.push(makeDiff("removed-tag", path, parentPath, tag,
        `标签 <${tag}> 不在白名单，已删除`,
        { html: srcEl.outerHTML }));
      return null;
    }
    const out = srcEl.ownerDocument.createElement(tag);
    pathMap.set(out, path);
    sanitizeAttrs(srcEl, out, path, parentPath, diffs);
    sanitizeChildren(srcEl, out, path, diffs, pathMap);
    return out;
  }

  function sanitizeChildren(srcEl, outEl, path, diffs, pathMap) {
    for (const child of Array.from(srcEl.childNodes)) {
      if (child.nodeType === Node.TEXT_NODE) {
        outEl.appendChild(outEl.ownerDocument.createTextNode(child.data));
      } else if (child.nodeType === Node.ELEMENT_NODE) {
        const cp = childPath(path, child);
        const clean = sanitizeElement(child, cp, path, diffs, pathMap);
        if (clean) outEl.appendChild(clean);
      }
    }
  }

  // 全量清洗：返回 原树根、工作树根、差异列表、路径映射。
  function sanitizeDocument(html) {
    const originalRoot = parseHTML(html);
    const workingRoot = originalRoot.ownerDocument.createElement("div");
    const diffs = [];
    const pathMap = new WeakMap();
    sanitizeChildren(originalRoot, workingRoot, "/", diffs, pathMap);
    return { originalRoot, workingRoot, diffs, pathMap };
  }

  function findOriginalByPath(originalRoot, path) {
    if (path === "/") return originalRoot;
    let node = originalRoot;
    for (const seg of splitPath(path)) {
      const m = /^(.*)\[(\d+)\]$/.exec(seg);
      const tag = m[1];
      const want = Number(m[2]);
      let idx = 0;
      let found = null;
      for (const child of node.children) {
        if (child.tagName.toLowerCase() === tag) {
          idx++;
          if (idx === want) { found = child; break; }
        }
      }
      if (!found) return null;
      node = found;
    }
    return node;
  }

  function locateWorking(workingRoot, pathMap, path) {
    const queue = [workingRoot];
    while (queue.length) {
      const el = queue.shift();
      if (pathMap.get(el) === path) return el;
      queue.push(...el.children);
    }
    return null;
  }

  // 修复一个差异后只重算相关子树：
  // 以 subtreePath 为根重新清洗原树对应节点，生成新差异；
  // 子树内已解决的差异按稳定 key 保留状态，其余替换为新结果。
  function recomputeSubtree(session, subtreePath) {
    const srcEl = findOriginalByPath(session.originalRoot, subtreePath);
    const fresh = [];
    if (srcEl) {
      const parentPath = subtreePath.replace(/\/[^/]+$/, "") || "/";
      const tmpMap = new WeakMap();
      sanitizeElement(srcEl, subtreePath, parentPath, fresh, tmpMap);
    }
    const prefix = subtreePath === "/" ? "/" : subtreePath + "/";
    const inSubtree = (p) => p === subtreePath || p.startsWith(prefix);
    const resolved = new Map();
    session.diffs = session.diffs.filter((d) => {
      if (!inSubtree(d.path)) return true;
      if (d.status !== "pending") resolved.set(d.key, d);
      return false;
    });
    for (const f of fresh) {
      const kept = resolved.get(f.key);
      session.diffs.push(kept || f);
    }
    return fresh.length;
  }

  // 恢复一个差异对应的原内容到工作树。
  function applyRestore(session, d) {
    const { workingRoot, originalRoot, pathMap } = session;
    if (d.type === "removed-tag") {
      const srcEl = findOriginalByPath(originalRoot, d.path);
      const parent = d.parentPath === "/"
        ? workingRoot
        : locateWorking(workingRoot, pathMap, d.parentPath);
      if (!srcEl || !parent) return false;
      const clone = srcEl.cloneNode(true);
      // 按原路径顺序找到插入点，保持父路径变化准确。
      let anchor = null;
      for (const child of parent.children) {
        const cp = pathMap.get(child);
        if (cp && comparePaths(cp, d.path) > 0) { anchor = child; break; }
      }
      parent.insertBefore(clone, anchor);
      // 恢复后该子树视为已确认安全，登记路径映射。
      const register = (el, p) => {
        pathMap.set(el, p);
        const srcKids = srcEl ? Array.from(srcEl.children) : [];
        Array.from(el.children).forEach((c, i) => {
          const srcChild = srcKids[i];
          if (srcChild) register(c, childPath(p, srcChild));
        });
      };
      register(clone, d.path);
      return true;
    }
    const target = locateWorking(workingRoot, pathMap, d.path);
    if (!target) return false;
    target.setAttribute(d.detail.attr, d.detail.oldValue);
    return true;
  }

  function exportHTML(session) {
    return session.workingRoot.innerHTML;
  }

  return {
    parseHTML, pathOf, comparePaths, sanitizeDocument, sanitizeElement,
    findOriginalByPath, locateWorking, recomputeSubtree, applyRestore,
    exportHTML, splitPath,
  };
})();
