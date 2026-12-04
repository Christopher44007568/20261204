// 极简 DOM 垫片：只实现渲染器用到的 API，供 Node 下做行为冒烟测试。

class SimpleElement {
  constructor(tagName, ownerDocument) {
    this.tagName = tagName.toUpperCase();
    this.ownerDocument = ownerDocument;
    this.attributes = new Map();
    this.dataset = new Proxy(this.attributes, {
      get(map, prop) {
        if (typeof prop !== "string") {
          return undefined;
        }
        if (!/^[a-z]/.test(prop)) {
          return undefined;
        }
        return map.get(attributeName(prop)) || undefined;
      },
      set(map, prop, value) {
        if (!/^erg[A-Z]/.test(prop)) {
          return true;
        }
        map.set(attributeName(prop), String(value));
        return true;
      },
      deleteProperty(map, prop) {
        map.delete(attributeName(prop));
        return true;
      },
      has(map, prop) {
        return map.has(attributeName(prop));
      },
    });
    this.children = [];
    this.parentNode = null;
    this._text = "";
    const self = this;
    this.classList = {
      add: (name) => {
        const current = (self.getAttribute("class") || "").split(/\s+/).filter(Boolean);
        if (!current.includes(name)) {
          self.setAttribute("class", [...current, name].join(" "));
        }
      },
      remove: (name) => {
        const current = (self.getAttribute("class") || "").split(/\s+/).filter(Boolean);
        self.setAttribute("class", current.filter((item) => item !== name).join(" "));
      },
    };
  }

  setAttribute(name, value) {
    this.attributes.set(name, String(value));
  }
  getAttribute(name) {
    return this.attributes.has(name) ? this.attributes.get(name) : null;
  }
  hasAttribute(name) {
    return this.attributes.has(name);
  }
  set className(value) {
    this.setAttribute("class", value);
  }
  get className() {
    return this.getAttribute("class") || "";
  }
  removeAttribute(name) {
    this.attributes.delete(name);
  }

  set textContent(value) {
    this._text = value;
    this.children = [];
  }
  get textContent() {
    return this._text + this.children.map((child) => child.textContent).join("");
  }
  set innerHTML(value) {
    this._text = "";
    this.children = parseNodes(value, this.ownerDocument, this);
  }
  get innerHTML() {
    return this.children.map((child) => child.outerHTML()).join("");
  }

  appendChild(child) {
    child.parentNode = this;
    this.children.push(child);
    return child;
  }
  insertAdjacentElement(position, element) {
    element.parentNode = this.parentNode;
    const index = this.parentNode.children.indexOf(this);
    this.parentNode.children.splice(index + 1, 0, element);
  }
  remove() {
    if (!this.parentNode) {
      return;
    }
    this.parentNode.children = this.parentNode.children.filter((child) => child !== this);
    this.parentNode = null;
  }
  querySelector(selector) {
    if (matches(this, selector.trim())) {
      return this;
    }
    return queryAll(this, selector)[0] || null;
  }
  querySelectorAll(selector) {
    if (matches(this, selector.trim()) && !selector.trim().includes(" ")) {
      return [this];
    }
    return queryAll(this, selector);
  }
  outerHTML() {
    const attrs = [...this.attributes]
      .map(([name, value]) => `${name}="${value}"`).join(" ");
    const head = `<${this.tagName.toLowerCase()}${attrs ? " " + attrs : ""}>`;
    if (this.tagName === "IMG" || this.tagName === "LINK") {
      return head;
    }
    return head + this.innerHTML + this._text + `</${this.tagName.toLowerCase()}>`;
  }
}

function camelCase(dashed) {
  return dashed.replace(/-([a-z])/g, (_, char) => char.toUpperCase());
}

// data-erg-original-src -> ergOriginalSrc
function datasetKey(attributeName) {
  return camelCase(attributeName.slice(5));
}

// 反向：ergOriginalSrc -> data-erg-original-src
function attributeName(datasetKeyName) {
  return "data-" + datasetKeyName
    .replace(/[A-Z]/g, (char) => `-${char.toLowerCase()}`);
}

function parseNodes(html, doc, parent) {
  const topNodes = [];
  const pattern = /<(\/?)([a-zA-Z][a-zA-Z0-9-]*)((?:\s+[^<>]*?)?)(\/?)>/g;
  let match;
  let lastIndex = 0;
  const stack = [];
  const voidTags = new Set(["img", "link", "source", "br", "hr", "input"]);
  const attach = (node) => {
    const container = stack.length ? stack[stack.length - 1] : parent;
    node.parentNode = container;
    container.children.push(node);
    if (!stack.length) {
      topNodes.push(node);
    }
  };
  while ((match = pattern.exec(html)) !== null) {
    const leadingText = html.slice(lastIndex, match.index);
    if (leadingText.trim()) {
      const textNode = new SimpleElement("#text", doc);
      textNode._text = leadingText;
      attach(textNode);
    }
    lastIndex = pattern.lastIndex;
    const tagName = match[2].toLowerCase();
    if (match[1] === "/") {
      for (let depth = stack.length - 1; depth >= 0; depth -= 1) {
        if (stack[depth].tagName === match[2].toUpperCase()) {
          stack.splice(depth, 1);
          break;
        }
      }
      continue;
    }
    const element = new SimpleElement(match[2], doc);
    const attrPattern = /([a-zA-Z-]+)\s*=\s*"([^"]*)"/g;
    let attrMatch;
    while ((attrMatch = attrPattern.exec(match[3] || "")) !== null) {
      element.setAttribute(attrMatch[1], attrMatch[2]);
    }
    attach(element);
    if (!voidTags.has(tagName) && !match[4]) {
      const closeTag = `</${match[2].toLowerCase()}>`;
      const closeIndex = html.toLowerCase().indexOf(closeTag, pattern.lastIndex);
      if (closeIndex >= 0) {
        const inner = html.slice(pattern.lastIndex, closeIndex);
        if (!inner.includes("<")) {
          element._text = inner;
          pattern.lastIndex = closeIndex + closeTag.length;
          lastIndex = pattern.lastIndex;
        } else {
          stack.push(element);
        }
      }
    }
  }
  const tail = html.slice(lastIndex);
  if (tail.trim()) {
    const textNode = new SimpleElement("#text", doc);
    textNode._text = tail;
    attach(textNode);
  }
  return topNodes;
}

function queryAll(root, selector) {
  const result = [];
  const parts = selector.trim().split(/\s+/);
  const walk = (element) => {
    for (const child of element.children || []) {
      if (parts.length === 1 && matches(child, parts[0])) {
        result.push(child);
      }
      walk(child);
    }
  };
  walk(root);
  if (parts.length > 1) {
    const ancestors = result.length ? result : queryAll(root, parts[0]);
    return ancestors.flatMap((ancestor) => queryAll(ancestor, parts.slice(1).join(" ")));
  }
  return result;
}

function matches(element, selector) {
  const trimmed = selector.trim();
  if (trimmed.startsWith(".")) {
    const className = trimmed.slice(1);
    return (element.getAttribute("class") || "").split(/\s+/).includes(className);
  }
  const compoundMatch = trimmed.match(/^([a-zA-Z][a-zA-Z0-9-]*)(\[.+)$/);
  if (compoundMatch) {
    return element.tagName === compoundMatch[1].toUpperCase()
      && matches(element, compoundMatch[2]);
  }
  if (trimmed.startsWith("[") && trimmed.endsWith("]")) {
    const raw = trimmed.slice(1, -1);
    const [name, expected] = raw.split("=");
    const attributeNameToCheck = name.startsWith("data-") ? attrName(name) : name;
    if (!element.hasAttribute(attributeNameToCheck)) {
      return false;
    }
    if (expected) {
      return element.getAttribute(attributeNameToCheck) === expected.slice(1, -1);
    }
    return true;
  }
  if (trimmed.includes("[")) {
    const [tag, attrPart] = trimmed.split("[");
    const attrNameRaw = attrPart.slice(0, -1).split("=")[0];
    const realAttr = attrNameRaw.startsWith("data-") ? attrName(attrNameRaw) : attrNameRaw;
    if (element.tagName !== tag.toUpperCase() || !element.hasAttribute(realAttr)) {
      return false;
    }
    const expected = attrPart.slice(0, -1).split("=")[1];
    if (expected) {
      return element.getAttribute(attrName(attrNameRaw)) === expected.slice(1, -1);
    }
    return true;
  }
  return element.tagName === trimmed.toUpperCase();
}

function attrName(datasetName) {
  if (datasetName.startsWith("data-")) {
    return datasetName;
  }
  if (["src", "href", "style", "rel", "class"].includes(datasetName)) {
    return datasetName;
  }
  return attributeName(datasetName);
}

export function createDocument() {
  const doc = {
    defaultView: { location: { href: "http://localhost/doc" } },
    body: new SimpleElement("body", null),
    createElement(tag) {
      return new SimpleElement(tag, this);
    },
    querySelector(selector) {
      return this.body.querySelector(selector);
    },
    querySelectorAll(selector) {
      return this.body.querySelectorAll(selector);
    },
  };
  doc.body.ownerDocument = doc;
  return doc;
}
