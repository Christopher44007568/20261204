// sandbox.js — 渲染前阻断外部请求，并把被阻断/缺失的资源替换为稳定占位。
// 渲染发生在完全沙箱化的 iframe 中（opaque origin，禁止访问宿主存储）。
"use strict";

const CSP =
  "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'; " +
  "img-src data:; font-src 'none'; connect-src 'none'; form-action 'none'";

// 注入到沙箱内的可信脚本：只负责把链接点击转发给宿主页面。
const SANDBOX_HOOK = `<script>(function(){
  document.addEventListener('click', function (ev) {
    var a = ev.target.closest && ev.target.closest('a[data-blocked-href]');
    if (!a) return;
    ev.preventDefault();
    parent.postMessage({ type: 'mail-link-click', url: a.getAttribute('data-blocked-href') }, '*');
  }, true);
})();<\/script>`;

function isExternalURL(u) {
  return /^https?:\/\//i.test(u) || /^\/\//.test(u) || u.startsWith("/");
}

function clampSize(v, fallback, max) {
  const n = parseInt(v, 10);
  // 保底 24px：1×1 追踪像素也需要可见、稳定的占位。
  if (Number.isFinite(n) && n > 0) return Math.min(Math.max(n, 24), max);
  return fallback;
}

// sanitizeEmail 返回 { srcdoc, blocked }。
// blocked: [{ kind: 'image'|'font'|'style'|'link'|'script'|'embed'|'form', url, reason }]
// reason: 'blocked'（策略阻断）| 'missing'（缺资源）| 'policy'（危险结构）
function sanitizeEmail(html, verdicts) {
  const doc = new DOMParser().parseFromString(html, "text/html");
  const blocked = [];
  const reasonFor = (url) => (verdicts && verdicts[url] === "missing" ? "missing" : "blocked");

  // 1) 危险结构：script / iframe / object / embed / form 一律移除（策略阻断）。
  const dangerTags = { script: "script", iframe: "embed", object: "embed", embed: "embed", form: "form" };
  for (const [tag, kind] of Object.entries(dangerTags)) {
    for (const el of [...doc.querySelectorAll(tag)]) {
      blocked.push({ kind, url: el.getAttribute("src") || el.getAttribute("action") || `<${tag}>`, reason: "policy" });
      el.remove();
    }
  }
  // 内联事件处理器（onload 等）一并清除。
  for (const el of doc.querySelectorAll("*")) {
    for (const attr of [...el.attributes]) {
      if (/^on/i.test(attr.name)) el.removeAttribute(attr.name);
    }
  }

  // 2) 外部样式表与字体：渲染前阻断，字体保留稳定占位。
  for (const link of [...doc.querySelectorAll('link[rel~="stylesheet"]')]) {
    blocked.push({ kind: "style", url: link.getAttribute("href") || "", reason: reasonFor(link.getAttribute("href") || "") });
    link.remove();
  }
  const blockedFonts = [];
  for (const styleEl of [...doc.querySelectorAll("style")]) {
    let css = styleEl.textContent || "";
    css = css.replace(/@import\s+url\(([^)]+)\)\s*;?/gi, (_, u) => {
      const url = u.replace(/['"]/g, "").trim();
      blocked.push({ kind: "style", url, reason: reasonFor(url) });
      return "";
    });
    css = css.replace(/@font-face\s*\{[^}]*\}/gi, (rule) => {
      const fam = /font-family\s*:\s*['"]?([^;'"}]+)/i.exec(rule);
      const src = /url\(([^)]+)\)/i.exec(rule);
      const url = src ? src[1].replace(/['"]/g, "").trim() : "";
      blocked.push({ kind: "font", url, reason: reasonFor(url) });
      blockedFonts.push(fam ? fam[1].trim() : "unknown");
      return "";
    });
    styleEl.textContent = css;
  }

  // 3) 图片：外部/本地请求一律阻断，替换为尺寸稳定的占位块。
  for (const img of [...doc.querySelectorAll("img")]) {
    const src = img.getAttribute("src") || "";
    if (src.startsWith("data:")) continue; // 内联 data 图无外部请求，保留。
    const reason = reasonFor(src);
    blocked.push({ kind: "image", url: src, reason });
    const w = clampSize(img.getAttribute("width"), 300, 1200);
    const h = clampSize(img.getAttribute("height"), 150, 1200);
    const ph = doc.createElement("span");
    ph.setAttribute("style",
      `display:inline-block;width:${w}px;height:${h}px;box-sizing:border-box;` +
      "border:2px dashed #b91c1c;background:#f6f8fa;color:#57606a;" +
      "font:12px sans-serif;text-align:center;vertical-align:middle;");
    ph.textContent = reason === "missing"
      ? `图片缺失（${w}×${h}）`
      : `图片已被策略阻断（${w}×${h}）`;
    img.replaceWith(ph);
  }

  // 4) 链接：移除 href，点击只显示摘要，不导航。
  for (const a of [...doc.querySelectorAll("a[href]")]) {
    const href = a.getAttribute("href");
    if (isExternalURL(href)) {
      blocked.push({ kind: "link", url: href, reason: "blocked" });
      a.removeAttribute("href");
      a.setAttribute("data-blocked-href", href);
      a.setAttribute("style", "color:#8c4a00;text-decoration:underline dotted;cursor:pointer;");
      a.setAttribute("title", "已阻断导航，点击查看目标摘要");
    }
  }

  // 5) 被阻断字体的稳定占位条，插在正文顶部。
  if (blockedFonts.length && doc.body) {
    const bar = doc.createElement("div");
    bar.setAttribute("style",
      "height:28px;line-height:28px;padding:0 10px;margin-bottom:8px;" +
      "border:1px dashed #b45309;color:#b45309;font:12px sans-serif;" +
      "background:#fff8f0;overflow:hidden;white-space:nowrap;");
    bar.textContent = "字体已被策略阻断：" + blockedFonts.join("、");
    doc.body.insertBefore(bar, doc.body.firstChild);
  }

  // 6) 注入 CSP（渲染前阻断一切外部请求）与可信钩子脚本。
  const meta = doc.createElement("meta");
  meta.setAttribute("http-equiv", "Content-Security-Policy");
  meta.setAttribute("content", CSP);
  doc.head.insertBefore(meta, doc.head.firstChild);
  doc.body.insertAdjacentHTML("beforeend", SANDBOX_HOOK);

  return { srcdoc: "<!DOCTYPE html>" + doc.documentElement.outerHTML, blocked };
}
