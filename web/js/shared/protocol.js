// Wire protocol shared by the sandbox shim and the host gateway.
// Message shapes are versioned so the two sides can reject mismatches.

export const PROTOCOL_VERSION = 1;

export const MESSAGE_TYPES = Object.freeze({
  DOWNLOAD_REQUEST: 'sandbox:download-request',
  DOWNLOAD_RESPONSE: 'host:download-response',
});

export const DECISIONS = Object.freeze({
  ALLOW: 'allow',
  RENAME: 'rename',
  BLOCK: 'block',
});

export const RECORD_STATUS = Object.freeze({
  QUEUED: 'queued',
  CHECKING: 'checking',
  AWAITING_APPROVAL: 'awaiting_approval',
  APPROVED: 'approved',
  RENAMED: 'renamed',
  BLOCKED: 'blocked',
  FAILED: 'failed',
  CLOSED: 'closed',
});

export function createRequestId() {
  if (globalThis.crypto?.randomUUID) {
    return globalThis.crypto.randomUUID();
  }
  return `req-${Date.now()}-${Math.random().toString(36).slice(2, 10)}`;
}

// Content identity used for de-duplication. Two requests with the same
// content, filename and sandbox refer to the same logical download.
export function contentKey({ sandboxId, filename, mime, size, sha256 }) {
  return [sandboxId, filename, mime, size, sha256].join('|');
}

export function buildRequestEnvelope(payload) {
  return {
    protocol: 'sandbox-download-gateway',
    version: PROTOCOL_VERSION,
    type: MESSAGE_TYPES.DOWNLOAD_REQUEST,
    ...payload,
  };
}

export function isRequestEnvelope(event) {
  const data = event?.data;
  return (
    Boolean(data) &&
    data.protocol === 'sandbox-download-gateway' &&
    data.version === PROTOCOL_VERSION &&
    data.type === MESSAGE_TYPES.DOWNLOAD_REQUEST
  );
}

export function buildResponseEnvelope(payload) {
  return {
    protocol: 'sandbox-download-gateway',
    version: PROTOCOL_VERSION,
    type: MESSAGE_TYPES.DOWNLOAD_RESPONSE,
    ...payload,
  };
}

export async function sha256Hex(blob, subtle = globalThis.crypto?.subtle) {
  const buffer = await blob.arrayBuffer();
  const digest = await subtle.digest('SHA-256', buffer);
  return Array.from(new Uint8Array(digest))
    .map((byte) => byte.toString(16).padStart(2, '0'))
    .join('');
}
