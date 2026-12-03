// Pure host-side record bookkeeping. No DOM or postMessage here so the
// locking and de-duplication rules are testable directly in Node.

import { RECORD_STATUS, contentKey } from '../shared/protocol.js';

export class LockedRecordError extends Error {
  constructor(requestId) {
    super(`record ${requestId} is locked and cannot be modified`);
    this.name = 'LockedRecordError';
    this.code = 'record_locked';
  }
}

export class DuplicateRequestError extends Error {
  constructor(requestId, originalRequestId) {
    super(
      `request ${requestId} duplicates an existing download (${originalRequestId})`,
    );
    this.name = 'DuplicateRequestError';
    this.code = 'duplicate_request';
    this.originalRequestId = originalRequestId;
  }
}

export class ApprovalStore {
  constructor() {
    this.records = new Map();
    this.contentIndex = new Map();
    this.sealedTargets = new Set();
  }

  register(metadata) {
    const key = contentKey(metadata);
    const existingId = this.contentIndex.get(key);
    if (existingId) {
      const original = this.records.get(existingId);
      original.duplicates.push(metadata.requestId);
      throw new DuplicateRequestError(metadata.requestId, existingId);
    }

    const record = {
      requestId: metadata.requestId,
      sandboxId: metadata.sandboxId,
      origin: metadata.origin,
      filename: metadata.filename,
      finalFilename: metadata.filename,
      mime: metadata.mime,
      size: metadata.size,
      sha256: metadata.sha256,
      status: RECORD_STATUS.QUEUED,
      locked: false,
      objectUrl: null,
      downloadActionTaken: false,
      failure: null,
      createdAt: Date.now(),
      updatedAt: Date.now(),
      duplicates: [],
      timeline: [{ at: Date.now(), status: RECORD_STATUS.QUEUED }],
    };
    this.records.set(record.requestId, record);
    this.contentIndex.set(key, record.requestId);
    return record;
  }

  get(requestId) {
    return this.records.get(requestId);
  }

  listForTarget(sandboxId) {
    return Array.from(this.records.values()).filter(
      (record) => record.sandboxId === sandboxId,
    );
  }

  transition(requestId, status, patch = {}) {
    const record = this._require(requestId);
    if (record.locked) throw new LockedRecordError(requestId);
    Object.assign(record, patch, {
      status,
      updatedAt: Date.now(),
    });
    record.timeline.push({ at: Date.now(), status, ...patch });
    return record;
  }

  // Append-only status updates are permitted on locked records: background
  // tasks keep running while user edits are frozen.
  appendStatus(requestId, status, patch = {}) {
    const record = this._require(requestId);
    Object.assign(record, patch, { status, updatedAt: Date.now() });
    record.timeline.push({ at: Date.now(), status, ...patch });
    return record;
  }

  decide(requestId, decision, { filename } = {}) {
    const record = this._require(requestId);
    if (record.locked) throw new LockedRecordError(requestId);
    if (
      record.status !== RECORD_STATUS.AWAITING_APPROVAL &&
      record.status !== RECORD_STATUS.CHECKING &&
      record.status !== RECORD_STATUS.QUEUED
    ) {
      throw new Error(
        `record ${requestId} already resolved as ${record.status}`,
      );
    }
    if (decision === 'block') {
      return this.transition(requestId, RECORD_STATUS.BLOCKED);
    }
    const patch = {};
    if (decision === 'rename') {
      if (!filename) throw new Error('rename requires a filename');
      patch.finalFilename = filename;
      return this.transition(requestId, RECORD_STATUS.RENAMED, patch);
    }
    return this.transition(requestId, RECORD_STATUS.APPROVED, patch);
  }

  // Freeze every record belonging to a sandbox target. Triggered when the
  // user switches the approval UI to another sandbox.
  sealTarget(sandboxId) {
    this.sealedTargets.add(sandboxId);
    for (const record of this.listForTarget(sandboxId)) {
      record.locked = true;
      record.timeline.push({ at: Date.now(), status: 'target_sealed' });
    }
  }

  isTargetSealed(sandboxId) {
    return this.sealedTargets.has(sandboxId);
  }

  // Removes every record for a sandbox and returns their object URLs so the
  // gateway can revoke them.
  purgeTarget(sandboxId) {
    const purged = [];
    for (const record of this.listForTarget(sandboxId)) {
      purged.push(record);
      this.contentIndex.delete(contentKey(record));
      this.records.delete(record.requestId);
    }
    this.sealedTargets.delete(sandboxId);
    return purged;
  }

  _require(requestId) {
    const record = this.records.get(requestId);
    if (!record) throw new Error(`unknown request ${requestId}`);
    return record;
  }
}
