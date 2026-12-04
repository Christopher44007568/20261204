/*
 * 零依赖最小 DOM 夹具：仅实现 anchor-dom.js 实际使用的接口，
 * 用于在没有浏览器/jsdom 的环境中测试 XPath 与重定位逻辑。
 */
"use strict";

let nodeSeq = 0;

class FakeNode {
  constructor(nodeType, nodeName, ownerDocument) {
    this.nodeType = nodeType;
    this.nodeName = nodeName;
    this.ownerDocument = ownerDocument;
    this.parentNode = null;
    this.childNodes = [];
    this.textContent = "";
    this._seq = ++nodeSeq;
  }

  get parentElement() {
    return this.parentNode && this.parentNode.nodeType === 1 ? this.parentNode : null;
  }

  get previousSibling() {
    if (!this.parentNode) return null;
    const idx = this.parentNode.childNodes.indexOf(this);
    return idx > 0 ? this.parentNode.childNodes[idx - 1] : null;
  }

  appendChild(child) {
    child.parentNode = this;
    this.childNodes.push(child);
    return child;
  }

  get children() {
    return this.childNodes.filter((n) => n.nodeType === 1);
  }
}

class FakeElement extends FakeNode {
  constructor(tag, doc) {
    super(1, tag.toUpperCase(), doc);
    this.tagName = tag.toUpperCase();
    this.dataset = {};
    this.className = "";
    this._ownText = "";
  }
  get textContent() {
    if (this.childNodes.length === 0) return this._ownText;
    return this.childNodes.map((c) => c.textContent).join("");
  }
  set textContent(value) {
    this._ownText = value;
  }
  querySelector(selector) {
    const tags = selector.split(",").map((s) => s.trim().toUpperCase());
    let found = null;
    const walk = (node) => {
      if (found) return;
      for (const child of node.childNodes) {
        if (child.nodeType === 1) {
          if (tags.includes(child.nodeName)) {
            found = child;
            return;
          }
          walk(child);
        }
      }
    };
    walk(this);
    return found;
  }
}

class FakeText extends FakeNode {
  constructor(text, doc) {
    super(3, "#text", doc);
    this.textContent = text;
  }
}

class FakeRange {
  constructor(doc) {
    this.doc = doc;
    this.startContainer = null;
    this.startOffset = 0;
    this.endContainer = null;
    this.endOffset = 0;
  }
  setStart(node, offset) {
    this.startContainer = node;
    this.startOffset = offset;
  }
  setEnd(node, offset) {
    this.endContainer = node;
    this.endOffset = offset;
  }
  selectNodeContents(node) {
    this.startContainer = node;
    this.startOffset = 0;
    this.endContainer = node;
    this.endOffset = node.nodeType === 3 ? node.textContent.length : node.childNodes.length;
  }
  _textOf(node) {
    if (node.nodeType === 3) return node.textContent;
    return node.childNodes.map((c) => this._textOf(c)).join("");
  }
  toString() {
    if (!this.startContainer) return "";
    const full = this._textOf(this.doc.body);
    const start = this.offsetInBody(this.startContainer, this.startOffset);
    const end = this.offsetInBody(this.endContainer, this.endOffset);
    return full.slice(start, end);
  }
  offsetInBody(container, offset) {
    let total = 0;
    const walk = (node) => {
      if (node === container) {
        total += container.nodeType === 3 ? offset : 0;
        return true;
      }
      if (node.nodeType === 3) {
        total += node.textContent.length;
        return false;
      }
      for (const child of node.childNodes) {
        if (walk(child)) return true;
      }
      return false;
    };
    walk(this.doc.body);
    return total;
  }
  surroundContents(mark) {
    const node = this.startContainer;
    if (this.startContainer !== this.endContainer) {
      throw new Error("跨节点选区不支持 surroundContents");
    }
    const before = node.textContent.slice(0, this.startOffset);
    const middle = node.textContent.slice(this.startOffset, this.endOffset);
    const after = node.textContent.slice(this.endOffset);
    const parent = node.parentNode;
    const idx = parent.childNodes.indexOf(node);
    parent.childNodes.splice(idx, 1);
    const textBefore = before ? new FakeText(before, this.doc) : null;
    const textAfter = after ? new FakeText(after, this.doc) : null;
    mark.textContent = middle;
    mark.parentNode = parent;
    const inserted = [textBefore, mark, textAfter].filter(Boolean);
    parent.childNodes.splice(idx, 0, ...inserted);
    inserted.forEach((n) => { if (n !== mark) n.parentNode = parent; });
  }
}

class FakeTreeWalker {
  constructor(root, whatToShow, filter) {
    this.nodes = [];
    this.index = -1;
    this.filter = filter;
    this.collect(root);
  }
  collect(node) {
    for (const child of node.childNodes) {
      if (child.nodeType === 3) {
        const decision = this.filter ? this.filter.acceptNode(child) : 1;
        if (decision === 1) this.nodes.push(child);
      } else {
        this.collect(child);
      }
    }
  }
  nextNode() {
    this.index += 1;
    return this.nodes[this.index] || null;
  }
}

global.NodeFilter = { SHOW_TEXT: 4, FILTER_ACCEPT: 1, FILTER_REJECT: 2 };

function makeDocument() {
  const doc = {
    nodeType: 9,
    title: "产品手册",
    createElement(tag) {
      return new FakeElement(tag, doc);
    },
    createRange() {
      return new FakeRange(doc);
    },
    createTreeWalker(root, whatToShow, filter) {
      return new FakeTreeWalker(root, whatToShow, filter);
    },
    querySelectorAll(selector) {
      const marks = [];
      const walk = (node) => {
        node.childNodes.forEach((child) => {
          if (child.nodeType === 1) {
            if (child.nodeName === "MARK" &&
                selector.includes('data-excerpt-id="' + child.dataset.excerptId + '"')) {
              marks.push(child);
            }
            walk(child);
          }
        });
      };
      walk(doc.body);
      return marks;
    },
    querySelector(selector) {
      return doc.querySelectorAll(selector)[0] || null;
    },
  };
  const html = new FakeElement("html", doc);
  const body = new FakeElement("body", doc);
  html.appendChild(body);
  doc.documentElement = html;
  doc.body = body;
  doc.defaultView = {
    getComputedStyle() {
      return { display: "block" };
    },
  };
  return doc;
}

function addSection(doc, heading, paragraphs) {
  const section = doc.createElement("section");
  const h2 = doc.createElement("h2");
  h2.appendChild(new FakeText(heading, doc));
  section.appendChild(h2);
  paragraphs.forEach((text) => {
    const p = doc.createElement("p");
    p.appendChild(new FakeText(text, doc));
    section.appendChild(p);
  });
  doc.body.appendChild(section);
  return section;
}

module.exports = { makeDocument, addSection, FakeElement, FakeText, FakeRange };
