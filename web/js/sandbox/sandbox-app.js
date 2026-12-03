import { DownloadShim } from './download-shim.js';

const params = new URLSearchParams(globalThis.location.search);
const sandboxId = params.get('sandboxId') || 'unknown-sandbox';
document.querySelector('#sandbox-label').textContent = sandboxId;

const shim = new DownloadShim({
  sandboxId,
  targetWindow: globalThis.parent,
});
shim.install();

const log = document.querySelector('#sandbox-log');
function appendLog(line) {
  log.textContent = `${new Date().toISOString()}  ${line}\n${log.textContent}`;
}

function buildBlob(kind) {
  switch (kind) {
    case 'text':
      return {
        blob: new Blob(['hello from sandbox'], { type: 'text/plain' }),
        filename: 'hello.txt',
      };
    case 'oversize':
      return {
        blob: new Blob([new Uint8Array(11 * 1024 * 1024)], {
          type: 'application/pdf',
        }),
        filename: 'too-big.pdf',
      };
    case 'badmime':
      return {
        blob: new Blob(['MZ binary'], { type: 'application/x-msdownload' }),
        filename: 'payload.exe',
      };
    case 'timeout':
      return {
        blob: new Blob([`timeout-${crypto.randomUUID()}`], {
          type: 'application/pdf',
        }),
        filename: 'upstream-timeout-demo.pdf',
      };
    case 'anchor': {
      const blob = new Blob(['anchor download'], { type: 'text/plain' });
      const token = URL.createObjectURL(blob);
      const anchor = document.createElement('a');
      anchor.download = 'anchor.txt';
      anchor.href = token;
      anchor.textContent = '审批通过前此链接不可直接下载';
      document.body.appendChild(anchor);
      anchor.click();
      return null;
    }
    case 'pdf':
    default:
      return {
        blob: new Blob(['%PDF-1.4 fake'], { type: 'application/pdf' }),
        filename: 'report.pdf',
      };
  }
}

for (const button of document.querySelectorAll('button[data-kind]')) {
  button.addEventListener('click', async () => {
    const built = buildBlob(button.dataset.kind);
    if (!built) return;
    try {
      const result = await shim.requestDownload(built.blob, {
        filename: built.filename,
      });
      appendLog(`已批准：${result.filename}`);
    } catch (error) {
      appendLog(`被拒绝：${error.code || 'error'} - ${error.message}`);
    }
  });
}
