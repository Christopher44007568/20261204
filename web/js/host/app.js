import { DownloadGateway } from './download-gateway.js';
import { DataServiceClient } from './data-service-client.js';
import { ApprovalUi } from './approval-ui.js';

const SANDBOX_IDS = ['sandbox-alpha', 'sandbox-beta'];

const ui = new ApprovalUi({
  container: document.querySelector('#approval-container'),
});
const gateway = new DownloadGateway({
  dataService: new DataServiceClient({ timeoutMs: 4000 }),
  approvalUi: ui,
});
gateway.start();

for (const sandboxId of SANDBOX_IDS) {
  const frame = document.querySelector(`#${sandboxId}`);
  gateway.registerSandbox({ sandboxId, frame, expectedOrigin: 'null' });
}

const select = document.querySelector('#target-select');
const counter = document.querySelector('#url-counter');
gateway.activeTarget = select.value;
refreshView();

select.addEventListener('change', () => {
  gateway.focusTarget(select.value);
  refreshView();
});

document.querySelector('#close-button').addEventListener('click', () => {
  const sandboxId = select.value;
  const result = gateway.closeSandbox(sandboxId);
  appendHostLog(`关闭 ${sandboxId}：释放 ${result.revoked} 个对象 URL，清除 ${result.purged} 条记录`);
  refreshView();
});

document.querySelector('#rebuild-button').addEventListener('click', () => {
  const sandboxId = select.value;
  const frame = document.querySelector(`#${sandboxId}`);
  gateway.rebuildSandbox(sandboxId, frame, 'null');
  frame.src = frame.src;
  appendHostLog(`重建 ${sandboxId}：旧会话的 URL 与监听已全部释放`);
  refreshView();
});

function refreshView() {
  const sandboxId = select.value;
  ui.render(gateway.store.listForTarget(sandboxId), {
    locked: gateway.store.isTargetSealed(sandboxId),
  });
  counter.textContent = `活动对象 URL：${gateway.urlRegistry.activeCount()}`;
}

function appendHostLog(line) {
  let target = document.querySelector('#host-log');
  if (!target) {
    target = document.createElement('pre');
    target.id = 'host-log';
    target.className = 'sandbox-log';
    document.querySelector('.host-panel').appendChild(target);
  }
  target.textContent = `${new Date().toISOString()}  ${line}\n${target.textContent}`;
}

globalThis.__downloadGateway = gateway;
