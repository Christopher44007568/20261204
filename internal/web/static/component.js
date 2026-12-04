"use strict";

let token = null;
let nonceSeq = 0;
const pending = new Map();
const logEl = document.getElementById("log");

function log(line, cls) {
  const div = document.createElement("div");
  if (cls) div.className = cls;
  div.textContent = `[${new Date().toLocaleTimeString()}] ${line}`;
  logEl.prepend(div);
}

window.parent.postMessage({ type: "component:ready" }, "*");

window.addEventListener("message", (event) => {
  if (event.origin !== location.origin) return;
  const msg = event.data || {};
  if (msg.type === "host:token") {
    token = msg.token;
    document.getElementById("token").textContent =
      `令牌 ${token.id} · 实例 ${token.instanceId} · 到期 ${token.expiresAt}`;
    log("已接收宿主短期能力令牌（重建后旧令牌不会继承）", "ok");
    return;
  }
  if (msg.type === "permission:result") {
    const resolver = pending.get(msg.nonce);
    if (!resolver) return;
    pending.delete(msg.nonce);
    resolver(msg);
  }
});

function requestCapability(capability, reason) {
  if (!token) {
    log(`申请 ${capability} 失败：尚无令牌（沙箱可能已关闭）`, "bad");
    return;
  }
  const nonce = `n_${++nonceSeq}`;
  const promise = new Promise((resolve) => pending.set(nonce, resolve));
  window.parent.postMessage(
    { type: "permission:request", nonce, capability, reason },
    location.origin
  );
  log(`发起申请 ${capability}（${reason}）`);
  promise.then((msg) => {
    if (msg.approved) {
      log(`${capability} 已授权`, "ok");
    } else {
      log(`${capability} 被拒绝：${msg.error || "用户拒绝（不影响其他能力）"}`, "bad");
    }
  });
}

document.querySelectorAll("button[data-cap]").forEach((button) => {
  button.addEventListener("click", () => {
    requestCapability(button.dataset.cap, button.dataset.reason);
  });
});
