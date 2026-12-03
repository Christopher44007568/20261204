// Runs INSIDE the sandboxed iframe. It prevents sandbox code from turning
// a Blob into a clickable blob: URL: anchor clicks are intercepted and the
// Blob is handed to the host for approval instead. No blob: URL is created
// inside the sandbox at any point.

import {
  MESSAGE_TYPES,
  buildRequestEnvelope,
  createRequestId,
  sha256Hex,
} from '../shared/protocol.js';

export class DownloadShim {
  constructor({ sandboxId, targetWindow, targetOrigin = '*' } = {}) {
    if (!sandboxId) throw new Error('sandboxId is required');
    if (!targetWindow) throw new Error('targetWindow (host) is required');
    this.sandboxId = sandboxId;
    this.targetWindow = targetWindow;
    this.targetOrigin = targetOrigin;
    this.pending = new Map();
    this.intercepted = new Map();
    this.installed = false;
    this._urlApi = globalThis.URL;
    this._originalCreate = this._urlApi?.createObjectURL;
    this._originalRevoke = this._urlApi?.revokeObjectURL;
    this._onClick = this._onClick.bind(this);
    this._onMessage = this._onMessage.bind(this);
  }

  install() {
    if (this.installed) return;
    this.installed = true;
    const doc = this._document();
    doc.addEventListener('click', this._onClick, true);
    this._addEventListener('message', this._onMessage);
    this._patchUrlApi();
  }

  uninstall() {
    if (!this.installed) return;
    this.installed = false;
    const doc = this._document();
    doc.removeEventListener('click', this._onClick, true);
    this._removeEventListener('message', this._onMessage);
    this._restoreUrlApi();
    this.intercepted.clear();
    for (const { reject } of this.pending.values()) {
      reject(new Error('sandbox shim uninstalled'));
    }
    this.pending.clear();
  }

  // Explicit API for sandbox applications that do not use anchor clicks.
  async requestDownload(blob, { filename, mime } = {}) {
    const actualMime = mime || blob.type || 'application/octet-stream';
    const actualName = filename || `download-${Date.now()}.bin`;
    const requestId = createRequestId();

    // Register before the first await so uninstall() can always settle it.
    const promise = new Promise((resolve, reject) => {
      this.pending.set(requestId, { resolve, reject, started: Date.now() });
    });

    const sha256 = await sha256Hex(blob);
    if (!this.pending.has(requestId)) {
      return promise;
    }
    this.targetWindow.postMessage(
      buildRequestEnvelope({
        requestId,
        sandboxId: this.sandboxId,
        origin: this._origin(),
        filename: actualName,
        mime: actualMime,
        size: blob.size,
        sha256,
        blob,
      }),
      this.targetOrigin,
    );
    promise.catch(() => {});
    return promise;
  }

  async _onClick(event) {
    const anchor = event.target?.closest?.('a[download]');
    if (!anchor) return;
    const href = anchor.href || '';
    if (!href.startsWith(PENDING_TOKEN_PREFIX)) return;

    event.preventDefault();
    event.stopPropagation();

    const stored = this._takeInterceptedBlob(href);
    if (!stored) {
      throw new Error(
        'download blocked: unknown pending token, no Blob is registered for approval',
      );
    }
    const { blob, filename } = stored;
    try {
      await this.requestDownload(blob, {
        filename: anchor.download || filename,
        mime: blob.type,
      });
    } finally {
      this._revokeToken(href);
    }
  }

  _onMessage(event) {
    const data = event.data;
    if (
      !data ||
      data.protocol !== 'sandbox-download-gateway' ||
      data.type !== MESSAGE_TYPES.DOWNLOAD_RESPONSE
    ) {
      return;
    }
    const pending = this.pending.get(data.requestId);
    if (!pending) return;
    this.pending.delete(data.requestId);
    if (data.approved) {
      pending.resolve({
        approved: true,
        requestId: data.requestId,
        filename: data.filename,
      });
    } else {
      pending.reject(
        Object.assign(new Error(data.reason || 'download blocked'), {
          code: data.code,
          requestId: data.requestId,
        }),
      );
    }
  }

  // Indirection points so Node tests can inject minimal DOM/BOM adapters.
  _document() {
    return globalThis.document;
  }

  _addEventListener(type, handler) {
    globalThis.addEventListener(type, handler);
  }

  _removeEventListener(type, handler) {
    globalThis.removeEventListener(type, handler);
  }

  _origin() {
    return globalThis.location ? String(globalThis.location.origin) : 'null';
  }

  _patchUrlApi() {
    if (!this._urlApi || !this._originalCreate) return;
    this._urlApi.createObjectURL = (blob) => {
      if (!(blob instanceof this._blobClass())) {
        return this._originalCreate(blob);
      }
      const token = `${PENDING_TOKEN_PREFIX}${createRequestId()}`;
      this.intercepted.set(token, {
        blob,
        filename: `download-${Date.now()}.bin`,
      });
      return token;
    };
    this._urlApi.revokeObjectURL = (token) => {
      if (this.intercepted.has(token)) {
        this.intercepted.delete(token);
        return;
      }
      this._originalRevoke?.(token);
    };
  }

  _restoreUrlApi() {
    if (!this._urlApi || !this._originalCreate) return;
    this._urlApi.createObjectURL = this._originalCreate;
    this._urlApi.revokeObjectURL = this._originalRevoke;
  }

  _blobClass() {
    return globalThis.Blob;
  }

  _takeInterceptedBlob(token) {
    const entry = this.intercepted.get(token);
    if (entry) this.intercepted.delete(token);
    return entry;
  }

  _revokeToken(token) {
    this.intercepted.delete(token);
  }

}

const PENDING_TOKEN_PREFIX = 'pending-download:';
