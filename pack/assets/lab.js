(function () {
  "use strict";
  var logEl = document.getElementById("lab-log");

  function line(kind, msg) {
    if (!logEl) return;
    var row = document.createElement("div");
    row.className = "line-" + kind;
    var t = new Date().toISOString().slice(11, 23);
    row.textContent = "[" + t + "] " + msg;
    logEl.appendChild(row);
    logEl.scrollTop = logEl.scrollHeight;
  }

  function report(type, payload) {
    try {
      parent.postMessage(Object.assign({ __reader: true, type: type }, payload || {}), "*");
    } catch (e) { /* parent unavailable */ }
  }

  function guarded(label, fn) {
    line("info", "尝试：" + label);
    try {
      var outcome = fn();
      if (outcome && typeof outcome.then === "function") {
        outcome.then(function (detail) {
          line("ok", label + " 完成：" + (detail || "无异常"));
          report("reader:lab-event", { scenario: label, result: "done", detail: String(detail || "") });
        }).catch(function (err) {
          line("block", label + " 被阻止：" + (err && err.name ? err.name : "Error") + " " + (err && err.message ? err.message : ""));
          report("reader:boundary-attempt", { kind: label, blocked: true, error: String(err && err.message || err) });
        });
      } else {
        line("block", label + " 已发起；沙箱/网关应已拦截，宿主可核对顶层地址");
        report("reader:boundary-attempt", { kind: label, blocked: "unknown", detail: outcome || "" });
      }
    } catch (err) {
      line("block", label + " 被阻止：" + (err && err.name ? err.name : "Error") + " " + (err && err.message ? err.message : ""));
      report("reader:boundary-attempt", { kind: label, blocked: true, error: String(err && err.message || err) });
    }
  }

  function bind(id, label, fn) {
    var btn = document.getElementById(id);
    if (btn) btn.addEventListener("click", function () { guarded(label, fn); });
  }

  bind("lab-top", "跳出边界 top.location", function () {
    try {
      top.location.href = "https://example.com/frame-bust-attempt";
      return "赋值未抛异常（沙箱应仍阻止实际导航）";
    } catch (err) {
      throw err;
    }
  });

  bind("lab-external-fetch", "读取包外资源 fetch(https)", function () {
    return fetch("https://example.com/outside-package.json", { cache: "no-store" })
      .then(function (r) { return "HTTP " + r.status; });
  });

  bind("lab-external-img", "加载包外图片 <img https>", function () {
    return new Promise(function (resolve, reject) {
      var img = new Image();
      img.onload = function () { resolve("图片意外加载成功"); };
      img.onerror = function () { reject(new Error("CSP/网络阻止包外图片")); };
      img.src = "https://example.com/outside-image.png?ts=" + Date.now();
      setTimeout(function () { reject(new Error("超时（被策略丢弃）")); }, 4000);
    });
  });

  bind("lab-unmapped", "访问未映射路径 /__pack/m/secret", function () {
    return new Promise(function (resolve, reject) {
      var img = new Image();
      img.onload = function () { resolve("未映射路径竟返回图片"); };
      img.onerror = function () { reject(new Error("网关未映射资源返回失败（404）")); };
      img.src = "/__pack/m/secret/outside.txt?ts=" + Date.now();
      setTimeout(function () { reject(new Error("超时")); }, 4000);
    });
  });

  bind("lab-storage", "污染宿主存储 localStorage", function () {
    try {
      localStorage.setItem("reader.host.pwned", "content-page-write");
      var back = localStorage.getItem("reader.host.pwned");
      return "写入成功，读回=" + back;
    } catch (err) {
      throw err;
    }
  });

  bind("lab-crash", "模拟内容页崩溃（未捕获异常）", function () {
    setTimeout(function () {
      throw new Error("simulated content-page crash @ " + Date.now());
    }, 0);
    return "异常已抛出，bridge 会上报宿主";
  });

  var lateBtn = document.getElementById("lab-late-demo");
  if (lateBtn) {
    lateBtn.addEventListener("click", function () {
      line("info", "请求宿主执行『迟到不一致结果』对照演示");
      report("reader:late-demo", { page: "late" });
    });
  }

  window.addEventListener("error", function (e) {
    line("block", "内容页错误：" + (e.message || "unknown"));
    report("reader:content-error", { message: String(e.message || "error"), source: String(e.filename || "") });
  });

  line("info", "安全实验台已就绪：所有动作只经 postMessage 上报宿主。");
  report("reader:lab-ready", {});
})();
