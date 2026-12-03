// Minimal DOM/BOM fakes: enough for the approval UI and gateway tests,
// no external test framework dependency required.

export class FakeElement {
  constructor(tagName = 'div', document) {
    this.tagName = tagName.toUpperCase();
    this.document = document;
    this.children = [];
    this.listeners = new Map();
    this.dataset = {};
    this.attrs = new Map();
    this.style = {};
    this.disabled = false;
    this.value = '';
    this.textContent = '';
    this.className = '';
    this.type = '';
    this.rel = '';
    this.download = '';
    this._href = '';
  }

  get href() {
    return this._href;
  }

  set href(value) {
    this._href = value;
  }

  setAttribute(name, value) {
    this.attrs.set(name, value);
  }

  getAttribute(name) {
    return this.attrs.get(name);
  }

  appendChild(child) {
    this.children.push(child);
    child.parentNode = this;
    return child;
  }

  replaceChildren() {
    this.children = [];
  }

  addEventListener(type, handler) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(handler);
  }

  removeEventListener(type, handler) {
    const list = this.listeners.get(type);
    if (!list) return;
    this.listeners.set(type, list.filter((entry) => entry !== handler));
  }

  dispatch(event) {
    if (!event.target) event.target = this;
    let node = this;
    while (node) {
      const list = node.listeners.get(event.type) || [];
      for (const handler of list) handler(event);
      node = node.parentNode;
    }
  }

  click() {
    this.dispatch({ type: 'click', target: this, preventDefault() {}, stopPropagation() {} });
  }

  closest(selector) {
    if (selector === 'a[download]' && this.tagName === 'A' && this.download) return this;
    return null;
  }

  createTextNode(text) {
    const node = new FakeElement('#text', this.document);
    node.textContent = text;
    return node;
  }
}

export class FakeDocument {
  constructor() {
    this.root = new FakeElement('root', this);
    this.listeners = new Map();
  }

  addEventListener(type, handler) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(handler);
  }

  removeEventListener(type, handler) {
    const list = this.listeners.get(type);
    if (!list) return;
    this.listeners.set(type, list.filter((entry) => entry !== handler));
  }

  createElement(tagName) {
    return new FakeElement(tagName, this);
  }

  createTextNode(text) {
    const node = new FakeElement('#text', this);
    node.textContent = text;
    return node;
  }
}

export class FakeUrlApi {
  constructor() {
    this.created = [];
    this.revoked = [];
    this.createObjectURL = this.createObjectURL.bind(this);
    this.revokeObjectURL = this.revokeObjectURL.bind(this);
  }

  createObjectURL(blob) {
    const url = `blob:fake/${this.created.length}-${blob.size}`;
    this.created.push({ url, blob });
    return url;
  }

  revokeObjectURL(url) {
    this.revoked.push(url);
  }
}

export class FakeTimers {
  constructor() {
    this.timers = new Map();
    this.nextId = 1;
  }

  setTimeout(fn) {
    const id = this.nextId++;
    this.timers.set(id, fn);
    return id;
  }

  clearTimeout(id) {
    this.timers.delete(id);
  }

  runAll() {
    for (const fn of this.timers.values()) fn();
    this.timers.clear();
  }
}
