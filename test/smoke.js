// 冒烟测试：用最小 DOM 桩加载 static/app.js，验证核心行为。
// 运行：node test/smoke.js（需先启动服务器或接受 fetch 失败降级）
"use strict";
const fs = require("fs");
const path = require("path");
const vm = require("vm");

function makeEl(tag) {
  return {
    tag,
    children: [],
    value: "",
    textContent: "",
    className: "",
    disabled: false,
    attrs: {},
    listeners: {},
    scrollTop: 0,
    scrollHeight: 0,
    addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); },
    appendChild(c) { this.children.push(c); return c; },
    remove() { this.removed = true; },
    setAttribute(k, v) { this.attrs[k] = v; },
    click() { (this.listeners.click || []).forEach((f) => f()); },
  };
}

const ids = {};
for (const id of ["edHtml", "edCss", "edJs", "consoleLog", "previewHost",
  "runStatus", "runBtn", "stopBtn", "clearConsole", "taskEvents",
  "stagedList", "ownerInput", "startTask", "cancelTask"]) {
  ids[id] = makeEl("el");
}
const windowListeners = {};
const sandbox = {
  console,
  document: {
    getElementById: (id) => ids[id],
    createElement: (tag) => makeEl(tag),
  },
  window: null,
  localStorage: { getItem: () => null, setItem: () => {} },
  fetch: async () => ({ json: async () => ([]) }),
  EventSource: class { close() {} },
};
sandbox.window = {
  addEventListener: (t, fn) => { (windowListeners[t] ||= []).push(fn); },
};
sandbox.globalThis = sandbox;
vm.createContext(sandbox);
vm.runInContext(fs.readFileSync(path.join(__dirname, "../static/app.js"), "utf8"), sandbox);

// 在加载后设置编辑器内容（加载时 localStorage 为空会填入默认草稿）
ids.edHtml.value = "<h1>x</h1>";
ids.edCss.value = "h1{color:red}";
ids.edJs.value = "console.log('hi'); while(true){}";

let failures = 0;
function check(name, cond) {
  console.log((cond ? "PASS" : "FAIL") + " " + name);
  if (!cond) failures++;
}

// 1. 运行：创建带 sandbox 限制的 iframe 新实例
ids.runBtn.click();
const iframe = ids.previewHost.children[0];
check("iframe created", !!iframe);
check("sandbox=allow-scripts only", iframe.attrs.sandbox === "allow-scripts");
check("srcdoc contains bridge", iframe.srcdoc.includes("__demoBridge"));
check("srcdoc contains user js", iframe.srcdoc.includes("while(true)"));
check("run disabled while running", ids.runBtn.disabled === true);

// 2. 消息桥：来自当前 iframe 的合法消息被接受
const msg = { source: iframe.contentWindow ?? (iframe.contentWindow = {}), data: null };
function fireMessage(source, data) {
  for (const fn of windowListeners.message || []) fn({ source, data });
}
fireMessage(iframe.contentWindow, { __demoBridge: 1, type: "console", level: "log", args: ["hello"] });
check("valid console message accepted", ids.consoleLog.children.length === 1);

// 3. 过滤：外部来源、错误协议、未知类型都被丢弃
fireMessage({}, { __demoBridge: 1, type: "console", level: "log", args: ["x"] });
fireMessage(iframe.contentWindow, { type: "console", level: "log", args: ["x"] });
fireMessage(iframe.contentWindow, { __demoBridge: 1, type: "eval", code: "1" });
check("foreign/invalid messages dropped", ids.consoleLog.children.length === 1);

// 4. 停止：销毁实例、释放资源、编辑器草稿保留
ids.stopBtn.click();
check("iframe removed on stop", iframe.removed === true);
check("run re-enabled after stop", ids.runBtn.disabled === false);
check("editor draft intact", ids.edJs.value.includes("while(true)"));

// 5. 重新运行使用全新实例
ids.runBtn.click();
const iframe2 = ids.previewHost.children[1];
check("rerun creates new instance", !!iframe2 && iframe2 !== iframe);

process.exit(failures ? 1 : 0);
