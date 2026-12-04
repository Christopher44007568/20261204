/*
 * 锚定核心：纯函数，不依赖 DOM，可在 Node 中直接测试。
 * 浏览器与 Node 均通过全局对象获取（window / globalThis）。
 */
(function (root) {
  const CONTEXT_LIMIT = 40;

  function normalizeText(value) {
    return String(value == null ? "" : value)
      .replace(/\s+/g, " ")
      .trim();
  }

  function clipContext(value) {
    const text = String(value || "");
    if (text.length <= CONTEXT_LIMIT) return text;
    return text.slice(text.length - CONTEXT_LIMIT);
  }

  /*
   * 上下文匹配：在整页可见文本中寻找“前缀 + 引文 + 后缀”的位置。
   * 采用回退策略：
   *  1. 前缀与后缀同时匹配（最强）
   *  2. 仅前缀匹配，且紧跟引文
   *  3. 仅后缀匹配
   *  4. 引文全文唯一匹配（无上下文时的兜底）
   * 返回 { start, end, strategy } 或 null。
   */
  function locateWithContext(fullText, quote, prefix, suffix) {
    const haystack = String(fullText || "");
    const needle = String(quote || "");
    if (!needle) return null;
    const pre = String(prefix || "");
    const suf = String(suffix || "");

    if (pre && suf) {
      const anchor = pre + needle + suf;
      const at = haystack.indexOf(anchor);
      if (at !== -1) {
        return { start: at + pre.length, end: at + pre.length + needle.length, strategy: "prefix-suffix" };
      }
    }
    if (pre) {
      let from = 0;
      for (;;) {
        const at = haystack.indexOf(pre, from);
        if (at === -1) break;
        const quoteStart = at + pre.length;
        if (haystack.startsWith(needle, quoteStart)) {
          return { start: quoteStart, end: quoteStart + needle.length, strategy: "prefix" };
        }
        from = at + 1;
      }
    }
    if (suf) {
      const anchor = needle + suf;
      const at = haystack.indexOf(anchor);
      if (at !== -1) {
        return { start: at, end: at + needle.length, strategy: "suffix" };
      }
    }
    let first = haystack.indexOf(needle);
    if (first === -1) return null;
    if (haystack.indexOf(needle, first + 1) !== -1) {
      return { start: first, end: first + needle.length, strategy: "quote-duplicate" };
    }
    return { start: first, end: first + needle.length, strategy: "quote-only" };
  }

  /*
   * 判断引文在结构改变后是否仍可重新定位。
   * 找不到任何匹配（locateWithContext 返回 null）即判定失效。
   */
  function isRelocatable(fullText, excerpt) {
    const match = locateWithContext(
      fullText,
      excerpt.text,
      excerpt.locator && excerpt.locator.prefix,
      excerpt.locator && excerpt.locator.suffix
    );
    return match != null;
  }

  /*
   * 同一来源身份下的锚点隔离键。
   * 两个同名页面（sourceId 不同）永远不会共用锚点。
   */
  function anchorKey(excerpt) {
    return excerpt.sourceId + "#" + excerpt.id;
  }

  /*
   * 依据来源身份过滤摘录，标题相同不影响隔离。
   */
  function filterBySource(excerpts, sourceId) {
    return (excerpts || []).filter((item) => item.sourceId === sourceId);
  }

  /*
   * 纯文本导出条目（不含任何标签），由 UI 拼装为下载内容。
   */
  function excerptToPlainLines(item, index) {
    const clean = (v) => String(v == null ? "" : v)
      .replace(/<script[\s\S]*?<\/script>/gi, "")
      .replace(/<[^>]*>/g, "")
      .replace(/</g, "＜")
      .replace(/>/g, "＞");
    const lines = [
      "===== 摘录 " + (index + 1) + " =====",
      "状态：" + clean(item.status),
      "标题：" + clean(item.sourceTitle),
      "标题路径：" + clean(item.titlePath),
      "来源身份：" + clean(item.sourceId),
      "来源路径：" + clean(item.sourcePath),
      "引文：" + clean(item.text),
    ];
    if (item.note) lines.push("笔记：" + clean(item.note));
    return lines;
  }

  const api = {
    normalizeText,
    clipContext,
    locateWithContext,
    isRelocatable,
    anchorKey,
    filterBySource,
    excerptToPlainLines,
    CONTEXT_LIMIT,
  };
  root.AnchorCore = api;
  if (typeof module !== "undefined" && module.exports) {
    module.exports = api;
  }
})(typeof globalThis !== "undefined" ? globalThis : this);
