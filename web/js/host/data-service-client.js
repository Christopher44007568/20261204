// Thin client for the Go data service. Network/timeout failures are
// converted to the same structured shape the service itself returns, so
// the gateway only has to handle one error contract.

export class DataServiceError extends Error {
  constructor(details) {
    super(details.message || 'data service failure');
    this.name = 'DataServiceError';
    Object.assign(this, details);
  }
}

export class DataServiceClient {
  constructor({
    endpoint = '/api/v1/downloads/inspect',
    fetchImpl = globalThis.fetch?.bind(globalThis),
    timeoutMs = 4000,
  } = {}) {
    if (!fetchImpl) throw new Error('a fetch implementation is required');
    this.endpoint = endpoint;
    this.fetchImpl = fetchImpl;
    this.timeoutMs = timeoutMs;
  }

  async inspect(metadata) {
    const started = Date.now();
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), this.timeoutMs);
    try {
      let response;
      try {
        response = await this.fetchImpl(this.endpoint, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(this._payload(metadata)),
          signal: controller.signal,
        });
      } catch (error) {
        throw new DataServiceError({
          ok: false,
          code: controller.signal.aborted
            ? 'client_timeout'
            : 'network_unreachable',
          message: error.message,
          requestId: metadata.requestId,
          timeout: controller.signal.aborted,
          retryable: true,
          elapsedMs: Date.now() - started,
        });
      }

      const body = await response.json().catch(() => ({}));
      if (!response.ok || body.ok === false) {
        throw new DataServiceError({
          ok: false,
          code: body.code || `http_${response.status}`,
          message: body.message || `HTTP ${response.status}`,
          requestId: body.requestId || metadata.requestId,
          upstream: body.upstream,
          timeout: Boolean(body.timeout),
          retryable: Boolean(body.retryable),
          elapsedMs: body.elapsedMs ?? Date.now() - started,
          violations: body.violations,
        });
      }
      return body;
    } finally {
      clearTimeout(timer);
    }
  }

  _payload(metadata) {
    return {
      requestId: metadata.requestId,
      sandboxId: metadata.sandboxId,
      origin: metadata.origin,
      filename: metadata.filename,
      mime: metadata.mime,
      size: metadata.size,
      sha256: metadata.sha256,
      expectedSha256: metadata.expectedSha256,
    };
  }
}
