(function () {
  "use strict";
  const bridge = window.IsolationBridge;
  const realmEl = document.querySelector("[data-realm]");
  const stateEl = document.querySelector("[data-state]");
  const titleEl = document.querySelector("[data-title]");
  const detailEl = document.querySelector("[data-detail]");
  const signal = document.querySelector("[data-signal]");
  let mode = "calm";
  let beats = 0;
  let loopTimer = null;

  function render(detail) {
    titleEl.textContent = mode === "error" ? "Contained fault" : mode === "beating" ? "Heartbeat" : "Calm";
    detailEl.textContent = detail || (mode === "error"
      ? "This realm threw; siblings were not touched."
      : mode === "beating" ? "Local interval running · " + beats + " beats" : "Local failure containment is armed.");
    signal.dataset.mode = mode;
    stateEl.dataset.mode = mode;
  }

  function emitState(reason) {
    bridge.emit("chaos:state", { mode, beats, reason, realmNonce: bridge.realmNonce });
  }

  function throwHere(source) {
    if (!bridge.isActive()) return;
    mode = "error";
    render("Throwing an uncaught error from " + source + "…");
    emitState("throw");
    bridge.reportError(new Error("intentional chaos fault inside realm " + bridge.realmNonce));
    window.setTimeout(function () {
      throw new Error("intentional chaos fault inside realm " + bridge.realmNonce);
    }, 0);
  }

  function recover(source) {
    if (!bridge.isActive()) return;
    mode = "calm";
    render("Recovered locally after " + source + ".");
    emitState("recover");
  }

  function heartbeat() {
    if (!bridge.isActive()) return;
    if (mode === "beating") return;
    mode = "beating";
    beats = 0;
    loopTimer = bridge.every(function () {
      beats += 1;
      render();
      emitState("heartbeat");
    }, 700);
    render();
    emitState("loop");
  }

  document.querySelector("[data-throw]").addEventListener("click", function () { throwHere("local button"); });
  document.querySelector("[data-recover]").addEventListener("click", function () { recover("local button"); });
  document.querySelector("[data-loop]").addEventListener("click", heartbeat);

  bridge.on("init", function (config) {
    realmEl.textContent = config.realmNonce;
    render();
  });
  bridge.on("chaos:throw", function () { throwHere("host command"); });
  bridge.on("chaos:normal", function () { recover("host command"); });
  bridge.on("chaos:loop", heartbeat);
  bridge.on("pause", function () {
    if (loopTimer) bridge.clearTimer(loopTimer);
    loopTimer = null;
    render("Timer cleared while paused.");
  });
  bridge.on("resume", function () {
    render();
    if (mode === "beating") heartbeat();
  });
})();
