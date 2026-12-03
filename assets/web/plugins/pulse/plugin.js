(function () {
  "use strict";
  const bridge = window.IsolationBridge;
  const realmEl = document.querySelector("[data-realm]");
  const ticksEl = document.querySelector("[data-ticks]");
  const stateEl = document.querySelector("[data-state]");
  const orb = document.querySelector("[data-orb]");
  const startButton = document.querySelector("[data-start]");
  const stopButton = document.querySelector("[data-stop]");
  const INTERVAL = 900;
  let timer = null;
  let ticks = 0;
  let running = false;
  let resumeAfterPause = false;

  function render() {
    ticksEl.textContent = String(ticks);
    stateEl.textContent = running ? "timer active · " + INTERVAL + "ms" : "timer idle";
    orb.classList.toggle("active", running);
    startButton.disabled = running || !bridge.can("timer");
    stopButton.disabled = !running;
  }

  function tick() {
    ticks += 1;
    render();
    bridge.emit("pulse:tick", { ticks, intervalMs: INTERVAL, realmNonce: bridge.realmNonce });
  }

  function start(source) {
    if (running) return;
    if (!bridge.can("timer")) {
      stateEl.textContent = "timer permission denied";
      return;
    }
    running = true;
    timer = bridge.every(tick, INTERVAL);
    render();
    bridge.emit("pulse:status", { running, intervalMs: INTERVAL, source });
  }

  function stop(source) {
    if (!running) return;
    running = false;
    if (timer) bridge.clearTimer(timer);
    timer = null;
    render();
    bridge.emit("pulse:status", { running, intervalMs: INTERVAL, source });
  }

  startButton.addEventListener("click", function () { start("local"); });
  stopButton.addEventListener("click", function () { stop("local"); });
  bridge.on("pulse:start", function () { start("host"); });
  bridge.on("pulse:stop", function () { stop("host"); });
  bridge.on("init", function (config) {
    realmEl.textContent = config.realmNonce;
    render();
    if (bridge.can("timer")) start("init");
  });
  bridge.on("pause", function () {
    resumeAfterPause = running;
    running = false;
    if (timer) bridge.clearTimer(timer);
    timer = null;
    render();
  });
  bridge.on("resume", function () {
    if (resumeAfterPause) start("resume");
  });
})();
