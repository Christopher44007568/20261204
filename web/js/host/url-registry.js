// Owns every blob: URL the host creates. The registry is the ONLY place
// object URLs are minted, and it never mints one before approval. All URLs
// are revoked when their sandbox closes or is rebuilt.

export class ObjectUrlRegistry {
  constructor({
    urlApi = globalThis.URL,
    autoRevokeMs = 60_000,
    timers = globalThis,
  } = {}) {
    this.urlApi = urlApi;
    this.autoRevokeMs = autoRevokeMs;
    this.timers = timers;
    this.entries = new Map();
  }

  // Called only after the user has allowed (or renamed) the download.
  mint(requestId, blob, sandboxId) {
    if (this.entries.has(requestId)) {
      return this.entries.get(requestId).url;
    }
    const url = this.urlApi.createObjectURL(blob);
    const entry = {
      url,
      sandboxId,
      revoked: false,
      timer: this.timers.setTimeout?.(
        () => this.revoke(requestId),
        this.autoRevokeMs,
      ),
    };
    this.entries.set(requestId, entry);
    return url;
  }

  revoke(requestId) {
    const entry = this.entries.get(requestId);
    if (!entry || entry.revoked) return;
    entry.revoked = true;
    if (entry.timer) this.timers.clearTimeout?.(entry.timer);
    this.urlApi.revokeObjectURL(entry.url);
    this.entries.delete(requestId);
  }

  revokeSandbox(sandboxId) {
    const ids = Array.from(this.entries.entries())
      .filter(([, entry]) => entry.sandboxId === sandboxId)
      .map(([requestId]) => requestId);
    ids.forEach((id) => this.revoke(id));
    return ids.length;
  }

  revokeAll() {
    const ids = Array.from(this.entries.keys());
    ids.forEach((id) => this.revoke(id));
    return ids.length;
  }

  activeCount() {
    return this.entries.size;
  }
}
