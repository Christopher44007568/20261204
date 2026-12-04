'use strict';

const CAPS = ['clipboard', 'download', 'storage', 'message'];
const CAP_META = {
  clipboard: { label: '剪贴板', icon: '📋', button: '复制文本到剪贴板' },
  download: { label: '下载', icon: '⬇️', button: '生成并下载文件' },
  storage: { label: '存储', icon: '🗄️', button: '写入存储' },
  message: { label: '消息', icon: '💬', button: '发送 postMessage' },
};
const SRC_LABEL = { default: '默认', inherited: '继承', explicit: '显式覆盖', undeclared: '未声明' };

const runtime = { plugin: null, cells: {}, pending: new Map(), seq: 0 };

function esc(v) {
  return String(v ?? '').replace(/[&<>"']/g, (ch) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
  })[ch]);
}

function postHost(msg) {
  window.parent.postMessage({ source: 'plugin-frame', ...msg }, '*');
}

function setStatus(cap, kind, html) {
  const el = document.getElementById(`status-${cap}`);
  if (!el) return;
  el.className = `e-status ${kind || ''}`;
  el.innerHTML = html;
}

function render() {
  const { plugin, cells } = runtime;
  if (!plugin) return;
  document.getElementById('boot').hidden = true;
  document.getElementById('app').hidden = false;
  document.getElementById('pName').textContent = `${plugin.name} v${plugin.version}`;
  document.getElementById('pMeta').textContent = `${plugin.id} · ${plugin.buildId} · gen${plugin.generation}`;

  const host = document.getElementById('entries');
  host.innerHTML = CAPS.map((cap) => {
    const meta = CAP_META[cap];
    const cell = cells[cap] || {};
    const declared = cell.declared !== false && plugin.declared?.includes(cap);
    const effective = cell.effective || 'deny';
    const source = cell.source || (declared ? 'default' : 'undeclared');
    const allowed = declared && effective === 'allow';

    if (!declared) {
      return `
        <div class="entry locked">
          <div class="e-title"><span class="e-icon">${meta.icon}</span>${meta.label}
            <span class="e-state undeclared">未声明</span></div>
          <div class="e-src">插件清单未声明该能力</div>
          <div class="e-actions"><button class="act" disabled>入口不存在（宿主能力不自动放行）</button></div>
          <div class="e-reason">${esc(cell.reason || '未在 manifest.declared 中声明，矩阵始终拒绝')}</div>
        </div>`;
    }

    let actionArea = '';
    if (cap === 'clipboard') {
      actionArea = `<div class="e-actions">
        <button class="act" data-cap="${cap}" data-action="clipboard" ${allowed ? '' : 'disabled'}>${meta.button}</button>
      </div>`;
    } else if (cap === 'download') {
      actionArea = `<div class="e-actions">
        <button class="act" data-cap="${cap}" data-action="download" ${allowed ? '' : 'disabled'}>${meta.button}</button>
      </div>`;
    } else if (cap === 'storage') {
      actionArea = `<div class="e-actions">
        <input class="e-input" id="kv-key-${cap}" value="note" aria-label="存储键" />
        <input class="e-input" id="kv-val-${cap}" value="hello-from-plugin" aria-label="存储值" />
        <button class="act" data-cap="${cap}" data-action="storage-set" ${allowed ? '' : 'disabled'}>写入</button>
        <button class="act secondary" data-cap="${cap}" data-action="storage-get" ${allowed ? '' : 'disabled'}>读取</button>
      </div>`;
    } else {
      actionArea = `<div class="e-actions">
        <input class="e-input" id="msg-text" value="你好，宿主！" aria-label="消息内容" />
        <button class="act" data-cap="${cap}" data-action="message" ${allowed ? '' : 'disabled'}>${meta.button}</button>
      </div>`;
    }

    const stateClass = allowed ? 'allow' : 'deny';
    const stateText = allowed ? '入口可用' : '入口已失效';
    return `
      <div class="entry ${allowed ? '' : 'dead'}">
        <div class="e-title"><span class="e-icon">${meta.icon}</span>${meta.label}
          <span class="e-state ${stateClass}">${stateText}</span></div>
        <div class="e-src">生效来源：${esc(SRC_LABEL[source] || source)}${cell.sourceLabel ? '（' + esc(cell.sourceLabel) + '）' : ''} · ${esc(cell.sourceRef || '')}</div>
        ${actionArea}
        <div class="e-status" id="status-${cap}">${allowed ? '等待操作' : '权限不可用'}</div>
        ${!allowed ? `<div class="e-reason">${esc(cell.reason || '该权限已被撤回或策略拒绝，入口按钮已禁用')}</div>` : ''}
      </div>`;
  }).join('');

  host.querySelectorAll('button.act[data-cap]').forEach((btn) => {
    btn.addEventListener('click', () => onEntryAction(btn.dataset.cap, btn.dataset.action));
  });
}

function invoke(cap, payload) {
  runtime.seq += 1;
  const reqId = `req-${Date.now()}-${runtime.seq}`;
  runtime.pending.set(reqId, cap);
  setStatus(cap, '', '调用已经宿主发往 Go API…');
  postHost({ type: 'plugin:invoke', reqId, pluginId: runtime.plugin.id, cap, payload, fault: 'ok' });
  setTimeout(() => {
    if (runtime.pending.has(reqId)) {
      runtime.pending.delete(reqId);
      setStatus(cap, 'err', '等待宿主响应超时');
    }
  }, 8000);
}

function onEntryAction(cap, action) {
  if (action === 'clipboard') {
    invoke(cap, { text: `来自 ${runtime.plugin.name} 的剪贴板内容 ${new Date().toLocaleTimeString('zh-CN')}` });
  } else if (action === 'download') {
    invoke(cap, {
      filename: `${runtime.plugin.id}-export.txt`,
      content: `插件 ${runtime.plugin.name} (${runtime.plugin.buildId}) 导出内容\n时间：${new Date().toISOString()}\n`,
    });
  } else if (action === 'storage-set') {
    const key = document.getElementById(`kv-key-${cap}`)?.value || 'note';
    const value = document.getElementById(`kv-val-${cap}`)?.value || '';
    invoke(cap, { action: 'set', key, value });
  } else if (action === 'storage-get') {
    const key = document.getElementById(`kv-key-${cap}`)?.value || 'note';
    invoke(cap, { action: 'get', key });
  } else if (action === 'message') {
    const text = document.getElementById('msg-text')?.value || '';
    invoke(cap, { text, at: new Date().toISOString() });
  }
}

window.addEventListener('message', (event) => {
  if (event.source !== window.parent) return;
  const msg = event.data;
  if (!msg || msg.source !== 'host') return;

  if (msg.type === 'host:init') {
    runtime.plugin = msg.plugin;
    runtime.cells = {};
    for (const c of msg.cells || []) runtime.cells[c.capability] = c;
    render();
    return;
  }
  if (msg.type === 'host:sync') {
    for (const [cap, patch] of Object.entries(msg.cells || {})) {
      runtime.cells[cap] = { ...(runtime.cells[cap] || {}), ...patch };
    }
    render();
    return;
  }
  if (msg.type === 'host:invoke-result') {
    const cap = runtime.pending.get(msg.reqId);
    runtime.pending.delete(msg.reqId);
    const resp = msg.resp || {};
    if (resp.ok) {
      const replay = resp.replayed ? `（超时重放 1 次，共 ${resp.attempts} 次尝试）` : `（${resp.attempts} 次尝试）`;
      setStatus(cap, 'ok', `✅ 成功 ${replay} · ${resp.durationMs}ms · ${esc(JSON.stringify(resp.result ?? {}))}`);
    } else {
      const e = resp.error || {};
      setStatus(cap, 'err', `❌ ${esc(e.code || 'error')}：${esc(e.reason || '调用异常')}${e.lastError ? '｜底层：' + esc(e.lastError) : ''}`);
    }
  }
});

postHost({ type: 'plugin:ready' });
