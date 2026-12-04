/* bridge.js — injected by the Go mapping gateway into packaged HTML pages.
 * Runs inside the sandboxed isolation frame. It never touches host storage
 * or the top window; it only reports observations to the host via
 * postMessage and obeys host scroll-restore commands. */
(function () {
  "use strict";
  if (window.__READER_BRIDGE__) return;
  window.__READER_BRIDGE__ = true;

  var selfOrigin = (function () {
    try { return new URL(window.location.href).origin; } catch (e) { return "*"; }
  })();

  function send(type, payload) {
    var msg = Object.assign({ __reader: true, type: type }, payload || {});
    try {
      window.parent.postMessage(msg, selfOrigin === "null" ? "*" : selfOrigin);
    } catch (e) {
      try { window.parent.postMessage(msg, "*"); } catch (_) {}
    }
  }

  function scrollMetrics() {
    var doc = document.documentElement;
    var y = window.pageYOffset || doc.scrollTop || document.body.scrollTop || 0;
    var max = Math.max(0, (doc.scrollHeight || 0) - (window.innerHeight || doc.clientHeight || 0));
    return { y: Math.round(y), max: Math.round(max) };
  }

  var lastSentY = -1;
  var scrollQueued = false;
  function reportScroll(force) {
    var m = scrollMetrics();
    if (!force && m.y === lastSentY) return;
    lastSentY = m.y;
    send("reader:scroll", { y: m.y, max: m.max, href: window.location.pathname });
  }
  function scheduleScroll() {
    if (scrollQueued) return;
    scrollQueued = true;
    requestAnimationFrame(function () {
      scrollQueued = false;
      reportScroll(false);
    });
  }
  window.addEventListener("scroll", scheduleScroll, { passive: true });
  window.addEventListener("resize", scheduleScroll, { passive: true });
  window.addEventListener("load", function () { reportScroll(true); });
  setTimeout(function () { reportScroll(true); }, 300);
  setTimeout(function () { reportScroll(true); }, 1200);

  window.addEventListener("message", function (event) {
    if (event.source !== window.parent) return;
    var data = event.data;
    if (!data || data.__readerHost !== true) return;
    if (data.type === "reader:restore-scroll") {
      var y = Math.max(0, Number(data.y) || 0);
      try { window.scrollTo(0, y); } catch (e) {}
      requestAnimationFrame(function () {
        var m = scrollMetrics();
        send("reader:scroll-ack", { requested: y, actual: m.y, max: m.max });
        reportScroll(true);
      });
    } else if (data.type === "reader:ping") {
      send("reader:ready", { href: window.location.href, metrics: scrollMetrics() });
    }
  });

  // Capture-phase link gate: every anchor click is classified by the host.
  document.addEventListener("click", function (event) {
    var target = event.target;
    var anchor = target && target.closest ? target.closest("a[href]") : null;
    if (!anchor) return;
    var raw = anchor.getAttribute("href") || "";
    if (raw === "" || raw.charAt(0) === "#") return; // in-page fragment
    var resolved;
    try {
      resolved = new URL(anchor.href, window.location.href);
    } catch (e) {
      return;
    }
    event.preventDefault();
    event.stopPropagation();
    send("reader:link", {
      url: resolved.href,
      raw: raw,
      text: (anchor.textContent || "").trim().slice(0, 120),
      title: anchor.getAttribute("title") || ""
    });
  }, true);

  // Report content-page failures so the host can show isolation notices.
  window.addEventListener("error", function (event) {
    send("reader:content-error", {
      message: String(event.message || "content error"),
      source: String(event.filename || ""),
      line: event.lineno || 0,
      col: event.colno || 0
    });
  });
  window.addEventListener("unhandledrejection", function (event) {
    var reason = event.reason;
    send("reader:content-error", {
      message: "unhandledrejection: " + String(reason && reason.message ? reason.message : reason)
    });
  });

  // Signals the host that the bridge is alive (the frame itself may still
  // be loading mapped sub-resources).
  send("reader:bridge-ready", { href: window.location.href });
})();
