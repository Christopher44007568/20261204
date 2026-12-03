(function () {
  "use strict";
  const bridge = window.IsolationBridge;
  const realmEl = document.querySelector("[data-realm]");
  const input = document.querySelector("[data-note-input]");
  const list = document.querySelector("[data-list]");
  const addButton = document.querySelector("[data-add]");
  const copyButton = document.querySelector("[data-copy]");
  const clearButton = document.querySelector("[data-clear]");
  let notes = [];

  function render() {
    list.textContent = "";
    if (!notes.length) {
      const li = document.createElement("li");
      li.className = "empty";
      li.textContent = "No notes yet.";
      list.appendChild(li);
    }
    notes.slice(-4).forEach(function (note) {
      const li = document.createElement("li");
      li.textContent = note.text;
      list.appendChild(li);
    });
    copyButton.disabled = !notes.length || !bridge.can("clipboard");
    clearButton.disabled = !notes.length || !bridge.can("state");
    addButton.disabled = !bridge.can("state");
  }

  function add(text, source) {
    if (!bridge.can("state")) return;
    const trimmed = String(text || "").trim();
    if (!trimmed) return;
    const note = { text: trimmed.slice(0, 80), at: Date.now(), source };
    notes.push(note);
    render();
    bridge.emit("note:added", { count: notes.length, text: note.text, realmNonce: bridge.realmNonce });
  }

  function copyLatest() {
    if (!notes.length || !bridge.can("clipboard")) return;
    bridge.emit("note:copied", { text: notes[notes.length - 1].text, channel: "host-mediated" });
  }

  addButton.addEventListener("click", function () {
    add(input.value, "local");
    input.value = "";
  });
  input.addEventListener("keydown", function (event) {
    if (event.key === "Enter") {
      add(input.value, "local");
      input.value = "";
    }
  });
  copyButton.addEventListener("click", copyLatest);
  clearButton.addEventListener("click", function () {
    if (!bridge.can("state")) return;
    notes = [];
    render();
  });

  bridge.on("init", function (config) {
    realmEl.textContent = config.realmNonce;
    render();
  });
  bridge.on("note:add", function (payload) {
    add(payload && payload.text ? payload.text : "host note", "host");
  });
  bridge.on("note:copy", copyLatest);
  bridge.on("note:clear", function () {
    if (!bridge.can("state")) return;
    notes = [];
    render();
  });
})();
