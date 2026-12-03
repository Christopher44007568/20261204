export class FakeWindow {
  constructor() {
    this.listeners = new Map();
    this.Blob = Blob;
  }

  addEventListener(type, fn) {
    if (!this.listeners.has(type)) this.listeners.set(type, []);
    this.listeners.get(type).push(fn);
  }

  removeEventListener(type, fn) {
    this.listeners.set(
      type,
      (this.listeners.get(type) || []).filter((entry) => entry !== fn),
    );
  }

  emit(event) {
    for (const fn of this.listeners.get('message') || []) fn(event);
  }
}

export class FakeFrame {
  constructor() {
    this.sent = [];
    this.contentWindow = {
      postMessage: (data) => this.sent.push(data),
    };
  }
}

export function requestEvent(frame, overrides = {}) {
  const blob = new Blob(['payload'], { type: 'application/pdf' });
  return {
    origin: 'null',
    source: frame.contentWindow,
    data: {
      protocol: 'sandbox-download-gateway',
      version: 1,
      type: 'sandbox:download-request',
      requestId: 'r1',
      sandboxId: 'sbx-a',
      origin: 'null',
      filename: 'a.pdf',
      mime: 'application/pdf',
      size: blob.size,
      sha256: 'hash-a',
      blob,
      ...overrides,
    },
  };
}
