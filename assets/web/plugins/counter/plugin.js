(function () {
  "use strict";
  const bridge = window.IsolationBridge;
  const countEl = document.querySelector("[data-count]");
  const epochEl = document.querySelector("[data-epoch]");
  const realmEl = document.querySelector("[data-realm]");
  const logEl = document.querySelector("[data-log]");
  let realmCount = 0;
  let epoch = 0;

  function hex() {
    const bytes = new Uint8Array(4);
    crypto.getRandomValues(bytes);
    return Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");
  }

  function render(message) {
    window.realmCount = realmCount;
    window.realmEpoch = epoch;
    countEl.textContent = String(realmCount);
    epochEl.textContent = `window.realmCount · epoch ${epoch} · ${bridge.realmNonce.slice(0, 10)}`;
    realmEl.textContent = bridge.realmNonce;
    if (message) logEl.textContent = message;
  }

  function announce(reason) {
    bridge.emit("counter:changed", {
      count: realmCount,
      epoch,
      reason,
      realmNonce: bridge.realmNonce,
    });
  }

  function increment(by) {
    if (!bridge.can("state")) {
      logEl.textContent = "state permission denied";
      return;
    }
    realmCount += Number(by) || 0;
    render("incremented by " + by);
    announce("increment");
  }

  function reset() {
    if (!bridge.can("state")) {
      logEl.textContent = "state permission denied";
      return;
    }
    realmCount = 0;
    epoch += 1;
    render("new local epoch");
    announce("reset");
  }

  document.querySelectorAll("[data-add]").forEach(function (button) {
    button.addEventListener("click", function () {
      increment(Number(button.dataset.add));
    });
  });
  document.querySelector("[data-reset]").addEventListener("click", reset);

  bridge.on("init", function (config) {
    epoch = 1;
    realmEl.textContent = config.realmNonce;
    render("realm initialized");
  });
  bridge.on("counter:increment", function (payload) {
    increment(payload && payload.by ? payload.by : 1);
  });
  bridge.on("counter:reset", function () {
    reset();
  });
  bridge.on("theme:set", function (payload) {
    if (!bridge.can("theme")) {
      logEl.textContent = "theme permission denied";
      return;
    }
    const hue = (payload && payload.hue) || "#ffb454";
    document.documentElement.style.setProperty("--accent", hue);
    render("tint applied locally");
  });
  bridge.on("resume", function () {
    render("resumed with retained realm");
  });
})();
