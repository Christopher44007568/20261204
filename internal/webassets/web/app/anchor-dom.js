/*
 * 锚定 DOM 层：在隔离 iframe 的文档上下文中运行。
 * 所有函数均显式接收 doc 参数，避免跨文档误用。
 */
(function (root) {
  const core = root.AnchorCore || (typeof require === "function" && require("./anchor-core.js"));

  function isElementNode(node) {
    return node && node.nodeType === 1;
  }

  function isTextNode(node) {
    return node && node.nodeType === 3;
  }

  /* 生成元素在其兄弟节点中的同标签序号，例如 section[2]。 */
  function elementStep(node) {
    const tag = node.nodeName.toLowerCase();
    let index = 1;
    let sibling = node.previousSibling;
    while (sibling) {
      if (isElementNode(sibling) && sibling.nodeName === node.nodeName) index += 1;
      sibling = sibling.previousSibling;
    }
    return tag + "[" + index + "]";
  }

  /* 文本/元素节点的 XPath，文本节点以 text()[n] 结尾。 */
  function getNodePath(node) {
    const doc = node.ownerDocument;
    if (node === doc.documentElement) return "/html";
    if (node === doc.body) return "/html/body";
    const parts = [];
    let current = node;
    while (current && current.nodeType !== 9 &&
           current.nodeName.toLowerCase() !== "html" &&
           current !== doc.body) {
      if (isTextNode(current)) {
        let textIndex = 1;
        let sibling = current.previousSibling;
        while (sibling) {
          if (isTextNode(sibling)) textIndex += 1;
          sibling = sibling.previousSibling;
        }
        parts.unshift("text()[" + textIndex + "]");
      } else if (isElementNode(current)) {
        parts.unshift(elementStep(current));
      }
      current = current.parentNode;
    }
    return "/html/body/" + parts.join("/");
  }

  function resolveNode(doc, path) {
    if (!path) return null;
    const steps = path.replace(/^\/html\/?/, "").split("/").filter(Boolean);
    let current = doc.documentElement;
    if (steps[0] && /^body(\[|$)/i.test(steps[0])) {
      current = doc.body;
      steps.shift();
    }
    for (const step of steps) {
      const match = /^([a-z0-9()]+?)(?:\[(\d+)\])?$/i.exec(step);
      if (!match) return null;
      if (match[1] === "text()") {
        const wanted = parseInt(match[2] || "1", 10);
        let count = 0;
        let found = null;
        for (const child of current.childNodes) {
          if (isTextNode(child)) {
            count += 1;
            if (count === wanted) {
              found = child;
              break;
            }
          }
        }
        current = found;
      } else {
        const wanted = parseInt(match[2] || "1", 10);
        let count = 0;
        let found = null;
        for (const child of current.children) {
          if (child.nodeName.toLowerCase() === match[1].toLowerCase()) {
            count += 1;
            if (count === wanted) {
              found = child;
              break;
            }
          }
        }
        current = found;
      }
      if (!current) return null;
    }
    return current;
  }

  /* 沿父级向上寻找最近的标题，构建“页面标题 > 章节 > 小节”路径。 */
  function buildTitlePath(doc, node) {
    const headings = [];
    let current = isTextNode(node) ? node.parentElement : node;
    while (current && current !== doc.body) {
      if (isElementNode(current)) {
        if (/^H[1-6]$/.test(current.nodeName)) {
          headings.unshift(core.normalizeText(current.textContent));
        } else {
          const heading = current.querySelector ? current.querySelector("h1,h2,h3,h4,h5,h6") : null;
          if (heading && isElementNode(heading)) {
            const label = core.normalizeText(heading.textContent);
            if (headings.indexOf(label) === -1) headings.unshift(label);
          }
        }
      }
      current = current.parentElement;
    }
    const docTitle = core.normalizeText(doc.title || (doc.querySelector("h1") || {}).textContent || "");
    return [docTitle].concat(headings).filter(Boolean).join(" > ");
  }

  function blockContainer(node) {
    const ownerDoc = node.ownerDocument;
    let current = isTextNode(node) ? node.parentElement : node;
    while (current && current !== ownerDoc.body) {
      const view = ownerDoc ? ownerDoc.defaultView : null;
      const display = view ? view.getComputedStyle(current).display : "block";
      if (/^(block|list-item|table-cell|flex|grid)$/.test(display)) return current;
      current = current.parentElement;
    }
    return current || ownerDoc.body;
  }

  /* 序列化当前选区为可持久化的定位信息。 */
  function serializeRange(doc, range) {
    const block = blockContainer(range.startContainer);
    const blockText = block.textContent;
    const selected = range.toString();

    /* 在块级容器的完整文本中定位选区起止偏移，
       从而稳定地切出引文前后的可见上下文。 */
    const preRange = doc.createRange();
    preRange.selectNodeContents(block);
    preRange.setEnd(range.startContainer, range.startOffset);
    const startOffset = preRange.toString().length;

    const endRange = doc.createRange();
    endRange.selectNodeContents(block);
    endRange.setEnd(range.endContainer, range.endOffset);
    const endOffset = endRange.toString().length;

    const rawPrefix = blockText.slice(0, startOffset);
    const rawSuffix = blockText.slice(endOffset);

    const locator = {
      startXPath: getNodePath(range.startContainer),
      startOffset: range.startOffset,
      endXPath: getNodePath(range.endContainer),
      endOffset: range.endOffset,
      prefix: core.clipContext(core.normalizeText(rawPrefix)),
      suffix: core.normalizeText(rawSuffix).slice(0, core.CONTEXT_LIMIT),
    };
    locator.quote = core.normalizeText(selected);
    return locator;
  }

  /* 第一优先：按 XPath 精确恢复 Range。 */
  function resolveByXPath(doc, locator) {
    try {
      const startNode = resolveNode(doc, locator.startXPath);
      const endNode = resolveNode(doc, locator.endXPath);
      if (!startNode || !endNode) return null;
      const range = doc.createRange();
      range.setStart(startNode, Math.min(locator.startOffset, startNode.textContent.length));
      range.setEnd(endNode, Math.min(locator.endOffset, endNode.textContent.length));
      const selected = core.normalizeText(range.toString());
      if (locator.quote && selected !== core.normalizeText(locator.quote)) {
        return null;
      }
      return range;
    } catch (err) {
      return null;
    }
  }

  function collectTextSegments(doc) {
    const walker = doc.createTreeWalker(doc.body, NodeFilter.SHOW_TEXT, {
      acceptNode(node) {
        if (!node.textContent || !node.textContent.trim()) return NodeFilter.FILTER_REJECT;
        const parent = node.parentElement;
        if (parent && /^(SCRIPT|STYLE|NOSCRIPT)$/.test(parent.nodeName)) return NodeFilter.FILTER_REJECT;
        return NodeFilter.FILTER_ACCEPT;
      },
    });
    const segments = [];
    let cursor = 0;
    let node = walker.nextNode();
    while (node) {
      const text = node.textContent;
      segments.push({ node, start: cursor, end: cursor + text.length });
      cursor += text.length;
      node = walker.nextNode();
    }
    return { segments, full: segments.map((s) => s.node.textContent).join("") };
  }

  function mapOffsetToTextNode(segments, offset) {
    for (const seg of segments) {
      if (offset <= seg.end) {
        return { node: seg.node, offset: Math.max(0, offset - seg.start) };
      }
    }
    const last = segments[segments.length - 1];
    return { node: last.node, offset: last.node.textContent.length };
  }

  /*
   * 结构改变后的上下文重定位：
   * XPath 失败时，用前缀/后缀在当前页面纯文本中重新找到引文，
   * 再映射回文本节点生成 Range。找不到则返回 null（由上层标记失效）。
   */
  function relocate(doc, excerpt) {
    const byPath = resolveByXPath(doc, Object.assign({ quote: excerpt.text }, excerpt.locator));
    if (byPath) return { range: byPath, strategy: "xpath" };

    const collected = collectTextSegments(doc);
    const match = core.locateWithContext(
      collected.full,
      excerpt.text,
      excerpt.locator && excerpt.locator.prefix,
      excerpt.locator && excerpt.locator.suffix
    );
    if (!match) return null;
    const startPoint = mapOffsetToTextNode(collected.segments, match.start);
    const endPoint = mapOffsetToTextNode(collected.segments, match.end);
    try {
      const range = doc.createRange();
      range.setStart(startPoint.node, startPoint.offset);
      range.setEnd(endPoint.node, endPoint.offset);
      return { range, strategy: match.strategy };
    } catch (err) {
      return null;
    }
  }

  function highlightRange(doc, range, excerptId) {
    if (doc.querySelector('mark[data-excerpt-id="' + excerptId + '"]')) return null;
    const mark = doc.createElement("mark");
    mark.className = "annotator-highlight";
    mark.dataset.excerptId = excerptId;
    try {
      range.surroundContents(mark);
      return mark;
    } catch (err) {
      /* 跨节点选区无法直接 surround，退化为不绘制标记，定位仍然成立。 */
      return null;
    }
  }

  function clearHighlights(doc) {
    doc.querySelectorAll("mark.annotator-highlight").forEach((mark) => {
      const parent = mark.parentNode;
      while (mark.firstChild) parent.insertBefore(mark.firstChild, mark);
      parent.removeChild(mark);
      parent.normalize && parent.normalize();
    });
  }

  root.AnchorDOM = {
    getNodePath,
    resolveNode,
    resolveByXPath,
    buildTitlePath,
    serializeRange,
    relocate,
    highlightRange,
    clearHighlights,
    collectTextSegments,
  };
  if (typeof module !== "undefined" && module.exports) {
    module.exports = root.AnchorDOM;
  }
})(typeof globalThis !== "undefined" ? globalThis : this);
