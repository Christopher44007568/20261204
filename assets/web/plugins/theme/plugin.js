(function () {
  "use strict";
  const bridge = window.IsolationBridge;
  const realmEl = document.querySelector("[data-realm]");
  const swatch = document.querySelector("[data-swatch]");
  const hueEl = document.querySelector("[data-hue]");
  const slider = document.querySelector("[data-slider]");
  let hue = 198;

  function hslToHex(h, s = 78, l = 68) {
    s /= 100;
    l /= 100;
    const f = (n) => {
      const k = (n + h / 30) % 12;
      const a = s * Math.min(l, 1 - l);
      const color = l - a * Math.max(-1, Math.min(k - 3, 9 - k, 1));
      return Math.round(255 * color).toString(16).padStart(2, "0");
    };
    return "#" + f(0) + f(8) + f(4);
  }

  function apply(value, source) {
    hue = ((Number(value) % 360) + 360) % 360;
    const hex = hslToHex(hue);
    document.documentElement.style.setProperty("--accent", hex);
    swatch.dataset.color = hex;
    swatch.style.background = "linear-gradient(135deg, " + hex + ", #10182a)";
    hueEl.textContent = hex + " · " + hue + "°";
    slider.value = String(hue);
    slider.disabled = !bridge.can("theme");
    if (source) {
      bridge.emit("theme:changed", { hex, hue, source, realmNonce: bridge.realmNonce });
    }
  }

  slider.addEventListener("input", function () {
    if (!bridge.can("theme")) return;
    apply(slider.value, "slider");
  });
  document.querySelectorAll("[data-preset]").forEach(function (button) {
    button.addEventListener("click", function () {
      if (!bridge.can("theme")) return;
      const hex = button.dataset.preset;
      const temp = document.createElement("div");
      temp.style.color = hex;
      const rgb = getComputedStyle(temp).color.match(/\d+/g).map(Number);
      const max = Math.max(...rgb), min = Math.min(...rgb);
      let h = 0;
      if (max !== min) {
        if (max === rgb[0]) h = 60 * ((rgb[1] - rgb[2]) / (max - min));
        else if (max === rgb[1]) h = 60 * (2 + (rgb[2] - rgb[0]) / (max - min));
        else h = 60 * (4 + (rgb[0] - rgb[1]) / (max - min));
      }
      if (h < 0) h += 360;
      apply(h, "preset");
    });
  });

  bridge.on("init", function (config) {
    realmEl.textContent = config.realmNonce;
    apply(hue, "");
  });
  bridge.on("theme:set", function (payload) {
    if (!bridge.can("theme")) return;
    apply(payload && payload.hue !== undefined ? payload.hue : hue, "host");
  });
  bridge.on("resume", function () {
    apply(hue, "");
  });
})();
