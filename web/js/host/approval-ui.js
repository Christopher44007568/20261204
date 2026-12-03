// Approval panel. The UI never decides policy itself; it presents the
// gateway's records and returns the user's choice as a plain object.
//
// Adapters (document, anchor factory) are injectable so the rendering and
// locking rules can be tested without a browser.

import { DECISIONS, RECORD_STATUS } from '../shared/protocol.js';

const STATUS_LABELS = {
  [RECORD_STATUS.QUEUED]: '排队中',
  [RECORD_STATUS.CHECKING]: '宿主校验中',
  [RECORD_STATUS.AWAITING_APPROVAL]: '等待审批',
  [RECORD_STATUS.APPROVED]: '已允许',
  [RECORD_STATUS.RENAMED]: '已重命名',
  [RECORD_STATUS.BLOCKED]: '已阻止',
  [RECORD_STATUS.FAILED]: '校验失败',
  [RECORD_STATUS.CLOSED]: '沙箱已关闭',
};

export class ApprovalUi {
  constructor({
    container,
    document = globalThis.document,
    anchorFactory,
  } = {}) {
    if (!container) throw new Error('container element is required');
    this.container = container;
    this.document = document;
    this.anchorFactory = anchorFactory || (() => this.document.createElement('a'));
    this.pendingResolvers = new Map();
  }

  // Returns a promise resolved once the user picks allow/rename/block.
  prompt(record) {
    const existing = this.pendingResolvers.get(record.requestId);
    if (existing?.promise) return existing.promise;
    const entry = {};
    entry.promise = new Promise((resolve) => {
      entry.resolve = resolve;
    });
    this.pendingResolvers.set(record.requestId, entry);
    return entry.promise;
  }

  resolvePrompt(requestId, choice) {
    const entry = this.pendingResolvers.get(requestId);
    const resolve = entry?.resolve;
    if (!resolve) return false;
    this.pendingResolvers.delete(requestId);
    resolve(choice);
    return true;
  }

  render(records, { locked = false } = {}) {
    this.container.replaceChildren();
    if (!records.length) {
      const empty = this.document.createElement('p');
      empty.textContent = '当前目标暂无下载审批记录';
      this.container.appendChild(empty);
      return;
    }

    for (const record of records) {
      this.container.appendChild(this._renderCard(record, locked));
    }
  }

  triggerDownload({ url, filename }) {
    const anchor = this.anchorFactory
      ? this.anchorFactory()
      : this.document.createElement('a');
    anchor.href = url;
    anchor.download = filename;
    anchor.rel = 'noopener';
    anchor.click();
    return Promise.resolve();
  }

  _renderCard(record, targetLocked) {
    const card = this.document.createElement('article');
    card.className = 'approval-card';
    card.dataset.requestId = record.requestId;

    const title = this.document.createElement('h3');
    title.textContent = record.filename;
    card.appendChild(title);

    card.appendChild(this._row('MIME', record.mime));
    card.appendChild(this._row('大小', `${record.size} 字节`));
    card.appendChild(this._row('来源', record.origin));
    card.appendChild(this._row('SHA-256', record.sha256));
    card.appendChild(this._row('状态', STATUS_LABELS[record.status] || record.status));

    if (record.failure) {
      const failure = this.document.createElement('pre');
      failure.className = 'failure';
      failure.textContent = this._formatFailure(record.failure);
      card.appendChild(failure);
    }

    const interactive =
      !targetLocked &&
      !record.locked &&
      record.status === RECORD_STATUS.AWAITING_APPROVAL;

    const actions = this.document.createElement('div');
    actions.className = 'actions';
    actions.appendChild(this._button('允许', DECISIONS.ALLOW, record, interactive));
    actions.appendChild(this._button('阻止', DECISIONS.BLOCK, record, interactive));

    const rename = this.document.createElement('input');
    rename.type = 'text';
    rename.value = record.finalFilename;
    rename.disabled = !interactive;
    rename.setAttribute('aria-label', '重命名下载文件');
    actions.appendChild(rename);

    const renameButton = this._button('重命名并允许', DECISIONS.RENAME, record, interactive);
    renameButton.dataset.rename = 'true';
    renameButton.addEventListener('click', () => {
      if (!interactive) return;
      this.resolvePrompt(record.requestId, {
        decision: DECISIONS.RENAME,
        filename: rename.value.trim() || record.filename,
      });
    });
    actions.appendChild(renameButton);

    card.appendChild(actions);

    if (targetLocked || record.locked) {
      const banner = this.document.createElement('p');
      banner.className = 'lock-banner';
      banner.textContent = '目标已切换，记录已锁定；后台任务继续执行，操作不可更改。';
      card.appendChild(banner);
    }
    return card;
  }

  _button(label, decision, record, interactive) {
    const button = this.document.createElement('button');
    button.type = 'button';
    button.textContent = label;
    button.disabled = !interactive;
    if (decision !== DECISIONS.RENAME) {
      button.addEventListener('click', () => {
        if (!interactive) return;
        this.resolvePrompt(record.requestId, { decision });
      });
    }
    return button;
  }

  _row(label, value) {
    const row = this.document.createElement('p');
    const strong = this.document.createElement('strong');
    strong.textContent = `${label}：`;
    row.appendChild(strong);
    row.appendChild(this.document.createTextNode(value));
    return row;
  }

  _formatFailure(failure) {
    const lines = [
      `code=${failure.code}`,
      failure.timeout ? `timeout=${failure.timeout}` : '',
      failure.upstream ? `upstream=${failure.upstream}` : '',
      failure.message ? `message=${failure.message}` : '',
    ].filter(Boolean);
    return lines.join('\n');
  }
}
