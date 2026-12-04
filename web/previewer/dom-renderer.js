// 浏览器 DOM 渲染器：通过移除/还原外部属性真正关闭外部资源入口，
// 并在原位置插入只包含来源域名的占位元素。

import { scanHtml } from "./scanner.js";

const TYPE_LABEL = {
  image: "图片",
  font: "字体",
  background: "背景",
};

const ESCAPE = /[.*+?^${}()|[\]\\]/g;

function escapeRegExp(text) {
  return text.replace(ESCAPE, "\\$&");
}

function neutralizedUrl(resource) {
  return `about:blank#erg-blocked-${resource.id}`;
}

// 将 CSS 中所有已知远程引用替换为 about:blank，杜绝外部连接。
export function neutralizeCss(cssText, resources) {
  let output = cssText;
  for (const resource of resources) {
    const pattern = new RegExp(
      `url\\((['"]?)${escapeRegExp(resource.url)}\\1\\)`, "g");
    output = output.replace(pattern, `url("${neutralizedUrl(resource)}")`);
  }
  return output;
}

export function restoreCssFor(cssText, resource) {
  const pattern = new RegExp(
    `url\\((['"]?)${escapeRegExp(neutralizedUrl(resource))}\\1\\)`, "g");
  return cssText.replace(pattern, `url("${resource.url}")`);
}

function placeholderHtml(resource) {
  return `<span class="erg-placeholder erg-type-${resource.type}"
      data-erg-placeholder="${resource.id}">
    <span class="erg-kind">已阻断${TYPE_LABEL[resource.type] || "资源"}</span>
    <span class="erg-domain">${resource.domain}</span>
  </span>`;
}

export class DomRenderer {
  constructor(doc, resources = []) {
    this.doc = doc;
    this.resources = resources;
    this.index = new Map(resources.map((resource) => [resource.id, resource]));
  }

  // 预处理：写入 HTML 后阻断全部远程资源，并对 <style> 做整体替换。
  prepare(root, html, baseUrl) {
    const doc = this.doc;
    const resources = scanHtml(html, baseUrl || doc.defaultView.location.href);
    this.resources = resources;
    this.index = new Map(resources.map((resource) => [resource.id, resource]));
    root.innerHTML = html;
    doc.__ergResources = resources;
    for (const styleElement of doc.querySelectorAll("style")) {
      styleElement.dataset.ergStyle = "1";
      styleElement.dataset.ergOriginalCss = styleElement.textContent;
      styleElement.textContent = neutralizeCss(styleElement.textContent, resources);
    }
    for (const resource of resources) {
      this.block(resource);
    }
    return resources;
  }

  // 精确找到持有某资源 URL 的元素（依据原始属性中保存的值）。
  locate(resource) {
    return [...this.doc.querySelectorAll("[data-erg-id]")].filter((element) =>
      element.dataset.ergId.split(",").includes(resource.id));
  }

  block(resource) {
    const doc = this.doc;
    const elements = this.matchingElements(resource);
    if (resource.context === "style-block") {
      if (!doc.querySelector(`[data-erg-slot="${resource.id}"]`)) {
        const panel = doc.querySelector("[data-erg-css-panel]") || this.createCssPanel();
        const slot = doc.createElement("span");
        slot.className = "erg-slot erg-css-slot";
        slot.dataset.ergSlot = resource.id;
        slot.innerHTML = placeholderHtml(resource);
        panel.appendChild(slot);
      }
      return;
    }
    for (const element of elements) {
      const ids = (element.dataset.ergId || "").split(",").filter(Boolean);
      if (!ids.includes(resource.id)) {
        ids.push(resource.id);
      }
      element.dataset.ergId = ids.join(",");
      if (resource.context === "style-attribute") {
        if (element.dataset.ergOriginalStyle === undefined) {
          element.dataset.ergOriginalStyle = element.getAttribute("style") || "";
        }
        element.removeAttribute("style");
      } else if (resource.attribute === "src") {
        if (element.dataset.ergOriginalSrc === undefined) {
          element.dataset.ergOriginalSrc = element.getAttribute("src") || "";
        }
        element.removeAttribute("src");
        element.removeAttribute("srcset");
      } else if (resource.attribute === "href") {
        if (element.dataset.ergOriginalHref === undefined) {
          element.dataset.ergOriginalHref = element.getAttribute("href") || "";
        }
        element.removeAttribute("href");
      }
      if (!doc.querySelector(`[data-erg-slot="${resource.id}"]`)) {
        const slot = doc.createElement("span");
        slot.className = "erg-slot";
        slot.dataset.ergSlot = resource.id;
        slot.innerHTML = placeholderHtml(resource);
        element.insertAdjacentElement("afterend", slot);
      }
    }
  }

  createCssPanel() {
    const panel = this.doc.createElement("div");
    panel.className = "erg-css-panel";
    panel.dataset.ergCssPanel = "1";
    this.doc.body.appendChild(panel);
    return panel;
  }

  matchingElements(resource) {
    const doc = this.doc;
    if (resource.context === "style-attribute") {
      return [...doc.querySelectorAll("[style]")].filter((element) =>
        (element.getAttribute("style") || "").includes(resource.url));
    }
    if (resource.attribute === "src") {
      return [...doc.querySelectorAll(`${resource.tag}[src]`)].filter((element) =>
        (element.getAttribute("src") || "").startsWith(resource.url.split("?")[0]));
    }
    if (resource.attribute === "href") {
      return [...doc.querySelectorAll(`${resource.tag}[href]`)].filter((element) =>
        (element.getAttribute("href") || "").includes(resource.url));
    }
    return [];
  }

  open(resource, options = {}) {
    for (const element of this.locate(resource)) {
      if (element.dataset.ergOriginalStyle !== undefined) {
        element.setAttribute("style", element.dataset.ergOriginalStyle);
      }
      if (element.dataset.ergOriginalSrc !== undefined) {
        element.setAttribute("src", element.dataset.ergOriginalSrc);
      }
      if (element.dataset.ergOriginalHref !== undefined) {
        element.setAttribute("href", element.dataset.ergOriginalHref);
      }
    }
    for (const styleElement of this.doc.querySelectorAll("style[data-erg-original-css]")) {
      styleElement.textContent = restoreCssFor(
        styleElement.dataset.ergOriginalCss, resource);
    }
    const slot = this.doc.querySelector(`[data-erg-slot="${resource.id}"]`);
    if (slot) {
      slot.remove();
    }
    this.doc.body.dataset.ergLastOpened =
      `${resource.id}:${options.oneOff ? "one-off" : "rule"}`;
  }

  // 取消放行：关闭已打开入口并恢复占位。
  close(resource) {
    for (const element of this.locate(resource)) {
      if (element.dataset.ergOriginalStyle !== undefined) {
        element.removeAttribute("style");
      }
      if (element.dataset.ergOriginalSrc !== undefined) {
        element.removeAttribute("src");
        element.removeAttribute("srcset");
      }
      if (element.dataset.ergOriginalHref !== undefined) {
        element.removeAttribute("href");
      }
    }
    for (const styleElement of this.doc.querySelectorAll("style[data-erg-original-css]")) {
      styleElement.textContent = neutralizeCss(
        styleElement.dataset.ergOriginalCss, this.resources);
    }
    if (!this.doc.querySelector(`[data-erg-slot="${resource.id}"]`)) {
      const anchor = this.locate(resource)[0];
      if (anchor) {
        const slot = this.doc.createElement("span");
        slot.className = "erg-slot";
        slot.dataset.ergSlot = resource.id;
        slot.innerHTML = placeholderHtml(resource);
        anchor.insertAdjacentElement("afterend", slot);
      }
    }
  }

  // 失败时只在原占位上叠加错误，来源域名与占位保持可见。
  markError(resource, error) {
    const slot = this.doc.querySelector(`[data-erg-slot="${resource.id}"]`);
    if (!slot) {
      return;
    }
    const placeholder = slot.querySelector(".erg-placeholder");
    placeholder.classList.add("erg-error");
    let note = placeholder.querySelector(".erg-error-note");
    if (!note) {
      note = this.doc.createElement("span");
      note.className = "erg-error-note";
      placeholder.appendChild(note);
    }
    note.textContent = `重载失败（来源仍为 ${resource.domain}${error ? `：${error}` : ""}）`;
  }
}
