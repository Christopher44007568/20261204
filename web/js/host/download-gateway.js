// Host-side approval gateway.
//
// Flow:
//   sandbox Blob -> postMessage -> verify sender -> four-axis check via
//   the Go data service -> user decision (allow/rename/block) -> ONLY then
//   mint a controlled object URL and perform exactly one download action.
//
// Repeated approvals of the same request are coalesced to one download, and
// closing/rebuilding a sandbox revokes every URL and removes every listener.

import {
  DECISIONS,
  RECORD_STATUS,
  buildResponseEnvelope,
  isRequestEnvelope,
} from '../shared/protocol.js';
import {
  ApprovalStore,
  DuplicateRequestError,
  LockedRecordError,
} from './approval-store.js';
import { ObjectUrlRegistry } from './url-registry.js';

export class DownloadGateway {
  constructor({
    dataService,
    approvalUi,
    urlRegistry = new ObjectUrlRegistry(),
    store = new ApprovalStore(),
    hostWindow = globalThis,
  } = {}) {
    if (!dataService) throw new Error('dataService is required');
    if (!approvalUi) throw new Error('approvalUi is required');
    this.dataService = dataService;
    this.approvalUi = approvalUi;
    this.urlRegistry = urlRegistry;
    this.store = store;
    this.hostWindow = hostWindow;

    this.sandboxes = new Map();
    this.downloadedKeys = new Set();
    this.blobs = new Map();
    this.resolutionWaiters = new Map();
    this.activeTarget = null;
    this._onMessage = this._onMessage.bind(this);
    this._listenerAttached = false;
    this.destroyed = false;
  }

  start() {
    if (this._listenerAttached) return;
    this.hostWindow.addEventListener('message', this._onMessage);
    this._listenerAttached = true;
  }

  registerSandbox({ sandboxId, frame, expectedOrigin = 'null' }) {
    if (!sandboxId || !frame) throw new Error('sandboxId and frame are required');
    if (this.sandboxes.has(sandboxId)) {
      throw new Error(`sandbox ${sandboxId} is already registered`);
    }
    this.sandboxes.set(sandboxId, { frame, expectedOrigin });
    if (this.activeTarget === null) this.activeTarget = sandboxId;
  }

  // Rebuild = destroy the old sandbox session completely, then register the
  // replacement frame. Every object URL and pending record is released.
  rebuildSandbox(sandboxId, frame, expectedOrigin) {
    this.closeSandbox(sandboxId);
    this.registerSandbox({ sandboxId, frame, expectedOrigin });
  }

  closeSandbox(sandboxId) {
    const revoked = this.urlRegistry.revokeSandbox(sandboxId);
    const purged = this.store.purgeTarget(sandboxId);
    for (const record of purged) {
      this.blobs.delete(record.requestId);
      const waiters = this.resolutionWaiters.get(record.requestId);
      if (waiters) {
        this.resolutionWaiters.delete(record.requestId);
        for (const resolve of waiters) resolve(undefined);
      }
    }
    this.sandboxes.delete(sandboxId);
    return { revoked, purged: purged.length };
  }

  // Switching the UI target seals (locks) the old target's records while its
  // in-flight checks keep running to completion.
  focusTarget(sandboxId) {
    if (sandboxId === this.activeTarget) return;
    if (this.activeTarget) this.store.sealTarget(this.activeTarget);
    this.activeTarget = sandboxId;
    this.approvalUi.render(
      sandboxId ? this.store.listForTarget(sandboxId) : [],
      { locked: sandboxId ? this.store.isTargetSealed(sandboxId) : false },
    );
  }

  destroy() {
    if (this._listenerAttached) {
      this.hostWindow.removeEventListener('message', this._onMessage);
      this._listenerAttached = false;
    }
    const revoked = this.urlRegistry.revokeAll();
    this.sandboxes.clear();
    this.blobs.clear();
    this.destroyed = true;
    return revoked;
  }

  _onMessage(event) {
    if (!isRequestEnvelope(event)) return;
    const data = event.data;
    const sandbox = this.sandboxes.get(data.sandboxId);

    if (!sandbox || event.source !== sandbox.frame.contentWindow) {
      this._reject(data, 'sender_unknown', 'message source is not a registered sandbox');
      return;
    }
    if (sandbox.expectedOrigin !== '*' && event.origin !== sandbox.expectedOrigin) {
      this._reject(data, 'origin_mismatch', `origin ${event.origin} was not expected`);
      return;
    }
    if (!(data.blob instanceof this.hostWindow.Blob)) {
      this._reject(data, 'missing_blob', 'request did not carry a Blob');
      return;
    }

    this._ingest(data).catch((error) => {
      if (this.store.get(data.requestId)) {
        this.store.appendStatus(data.requestId, RECORD_STATUS.FAILED, {
          failure: { code: error.code || 'internal', message: error.message },
        });
      }
      this._reject(data, error.code || 'internal', error.message);
    });
  }

  async _ingest(data) {
    let record;
    try {
      record = this.store.register(data);
    } catch (error) {
      if (error instanceof DuplicateRequestError) {
        return this._coalesceDuplicate(data, error.originalRequestId);
      }
      throw error;
    }

    this.blobs.set(record.requestId, data.blob);
    this.store.transition(record.requestId, RECORD_STATUS.CHECKING);

    let inspection;
    try {
      inspection = await this.dataService.inspect(data);
    } catch (error) {
      this.store.appendStatus(record.requestId, RECORD_STATUS.FAILED, {
        failure: {
          code: error.code,
          message: error.message,
          upstream: error.upstream,
          timeout: error.timeout,
        },
      });
      this._reject(data, error.code, error.message);
      this._render(record);
      this._notifyResolution(record.requestId);
      return;
    }

    if (!inspection.decision.allowed) {
      this.store.appendStatus(record.requestId, RECORD_STATUS.BLOCKED, {
        failure: {
          code: 'policy_denied',
          violations: inspection.decision.violations,
        },
      });
      this._reject(data, 'policy_denied', 'download rejected by host policy');
      this._render(record);
      this._notifyResolution(record.requestId);
      return;
    }

    this.store.appendStatus(record.requestId, RECORD_STATUS.AWAITING_APPROVAL);
    this._render(record);

    const choice = await this.approvalUi.prompt(record, {
      canInteract: !record.locked,
    });
    if (this.store.get(record.requestId)?.locked) {
      this._reject(data, 'target_locked', 'approval target was switched; record is sealed');
      this._notifyResolution(record.requestId);
      return;
    }
    await this._applyDecision(record, data.blob, choice);
  }

  async _applyDecision(record, blob, choice) {
    if (record.locked) {
      throw new LockedRecordError(record.requestId);
    }
    if (choice.decision === DECISIONS.BLOCK) {
      this.store.decide(record.requestId, DECISIONS.BLOCK);
      this._respond(record, false, { code: 'user_blocked', message: 'blocked by user' });
      this._render(record);
      this._notifyResolution(record.requestId);
      return;
    }

    if (choice.decision === DECISIONS.RENAME) {
      this.store.decide(record.requestId, DECISIONS.RENAME, {
        filename: choice.filename,
      });
      record = this.store.get(record.requestId);
    } else {
      this.store.decide(record.requestId, DECISIONS.ALLOW);
      record = this.store.get(record.requestId);
    }

    // The object address is (re)generated here, after approval. A fresh
    // controlled URL replaces anything that may have existed before.
    if (record.objectUrl) this.urlRegistry.revoke(record.requestId);
    const objectUrl = this.urlRegistry.mint(record.requestId, blob, record.sandboxId);
    this.store.appendStatus(record.requestId, record.status, { objectUrl });

    await this._performSingleDownload(record, objectUrl);
  }

  async _performSingleDownload(record, objectUrl) {
    const dedupeKey = [record.requestId, record.finalFilename, record.sha256].join('|');
    if (this.downloadedKeys.has(dedupeKey) || record.downloadActionTaken) {
      return;
    }
    record.downloadActionTaken = true;
    this.downloadedKeys.add(dedupeKey);
    await this.approvalUi.triggerDownload({
      url: objectUrl,
      filename: record.finalFilename,
    });
    this._respond(record, true, { filename: record.finalFilename });
    this._render(record);
    this._notifyResolution(record.requestId);
  }

  // Duplicate requests share the original request's outcome and never cause
  // a second download action, even if the user clicks approve repeatedly.
  async _coalesceDuplicate(duplicateData, originalRequestId) {
    const original = this.store.get(originalRequestId);
    const resolved = await this._waitForResolution(originalRequestId);
    if (!resolved) {
      this._reject(duplicateData, 'original_closed', 'original request was closed');
      return;
    }
    if (resolved.downloadActionTaken) {
      this._reject(duplicateData, 'duplicate_suppressed',
        'duplicate approval produces no additional download');
      return;
    }
    this._reject(duplicateData, `already_${resolved.status}`,
      `request merged into ${originalRequestId}`);
  }

  _waitForResolution(requestId) {
    const current = this.store.get(requestId);
    const terminal = [
      RECORD_STATUS.APPROVED,
      RECORD_STATUS.RENAMED,
      RECORD_STATUS.BLOCKED,
      RECORD_STATUS.FAILED,
      RECORD_STATUS.CLOSED,
    ];
    if (!current || terminal.includes(current.status)) {
      return Promise.resolve(current);
    }
    return new Promise((resolve) => {
      if (!this.resolutionWaiters.has(requestId)) {
        this.resolutionWaiters.set(requestId, []);
      }
      this.resolutionWaiters.get(requestId).push(resolve);
    });
  }

  _notifyResolution(requestId) {
    const waiters = this.resolutionWaiters.get(requestId);
    if (!waiters || !waiters.length) return;
    this.resolutionWaiters.delete(requestId);
    const record = this.store.get(requestId);
    for (const resolve of waiters) resolve(record);
  }

  _respond(record, approved, extra = {}) {
    const sandbox = this.sandboxes.get(record.sandboxId);
    if (!sandbox) return;
    sandbox.frame.contentWindow.postMessage(
      buildResponseEnvelope({
        requestId: record.requestId,
        approved,
        filename: record.finalFilename,
        ...extra,
      }),
      sandbox.expectedOrigin === '*' ? '*' : sandbox.expectedOrigin,
    );
  }

  _reject(data, code, message) {
    const sandbox = this.sandboxes.get(data.sandboxId);
    if (!sandbox) return;
    sandbox.frame.contentWindow.postMessage(
      buildResponseEnvelope({
        requestId: data.requestId,
        approved: false,
        code,
        message,
      }),
      sandbox.expectedOrigin === '*' ? '*' : sandbox.expectedOrigin,
    );
  }

  _render(record) {
    if (typeof this.approvalUi.render !== 'function') return;
    this.approvalUi.render(this.store.listForTarget(record.sandboxId), {
      locked: this.store.isTargetSealed(record.sandboxId),
    });
  }
}
