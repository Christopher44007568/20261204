// 纯函数：从 HTML/CSS 中抽取远程资源引用，不依赖 DOM。
// 资源类型分为三类：image（图片）、font（字体）、background（背景资源）。

export const RESOURCE_TYPES = ["image", "font", "background"];

export function originOf(url) {
  try {
    return new URL(url).origin;
  } catch {
    return null;
  }
}

export function domainOf(url) {
  try {
    return new URL(url).hostname;
  } catch {
    return null;
  }
}

export function isRemote(url, baseUrl) {
  let parsed;
  try {
    parsed = new URL(url);
  } catch {
    return false;
  }
  if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
    return false;
  }
  if (baseUrl) {
    try {
      return new URL(baseUrl).origin !== parsed.origin;
    } catch {
      return true;
    }
  }
  if (typeof window !== "undefined" && window.location) {
    try {
      return new URL(window.location.href).origin !== parsed.origin;
    } catch {
      return true;
    }
  }
  return true;
}

const IMG_EXT = /\.(png|jpe?g|gif|webp|avif|svg|ico|bmp)(\?|#|$)/i;
const FONT_EXT = /\.(woff2?|ttf|otf|eot)(\?|#|$)/i;

function classifyFontFamily(rawFamily) {
  const generic = new Set([
    "serif", "sans-serif", "monospace", "cursive", "fantasy",
    "system-ui", "ui-serif", "ui-sans-serif", "ui-monospace",
  ]);
  return !generic.has(rawFamily.toLowerCase());
}

// 抽取 <style> 与 style 属性中 url(...) 的外部引用，并按用途分类。
// font-family 上下文（@font-face）视为 font，background* 视为 background，
// 其余按扩展名归类，默认 image。
export function scanCssText(cssText, baseUrl) {
  const found = [];
  const urlPattern = /url\(\s*(['"]?)([^'")]+)\1\s*\)/gi;
  let match;
  while ((match = urlPattern.exec(cssText)) !== null) {
    const rawUrl = match[2].trim();
    if (rawUrl.startsWith("data:") || rawUrl.startsWith("blob:")) {
      continue;
    }
    let absolute;
    try {
      absolute = new URL(rawUrl, baseUrl).href;
    } catch {
      continue;
    }
    if (!isRemote(absolute, baseUrl)) {
      continue;
    }
    const before = cssText.slice(0, match.index);
    const faceIndex = before.lastIndexOf("@font-face");
    const braceIndex = before.lastIndexOf("}");
    const insideFontFace = faceIndex > braceIndex;
    const propIndex = before.lastIndexOf(";") + 1;
    const declaration = before.slice(propIndex);
    const inBackground = /background(-image)?\s*:[^;]*$/i.test(declaration);

    let type = "image";
    if (insideFontFace || FONT_EXT.test(rawUrl)) {
      type = "font";
    } else if (inBackground) {
      type = "background";
    } else if (IMG_EXT.test(rawUrl)) {
      type = "image";
    }
    found.push({ url: absolute, type, context: "css" });
  }
  return found;
}

function attr(tag, name) {
  const m = tag.match(new RegExp(`\\b${name}\\s*=\\s*(['"])([\\s\\S]*?)\\1`, "i"));
  return m ? m[2] : null;
}

// 扫描 HTML 文本，返回去重后的资源描述列表。
export function scanHtml(html, baseUrl = "http://localhost/") {
  const resources = new Map();
  const add = (url, type, context, extra = {}) => {
    if (!url || !isRemote(url, baseUrl)) {
      return;
    }
    const key = `${type}|${url}`;
    if (!resources.has(key)) {
      resources.set(key, {
        id: `r${resources.size + 1}`,
        url,
        domain: domainOf(url),
        type,
        context,
        ...extra,
      });
    }
  };

  const tagPattern = /<([a-zA-Z][a-zA-Z0-9-]*)((?:\s+[^<>]*?)?)(\/?)>/g;
  let tagMatch;
  while ((tagMatch = tagPattern.exec(html)) !== null) {
    const tagName = tagMatch[1].toLowerCase();
    const tagText = tagMatch[0];
    const attrs = tagMatch[2] || "";

    if (tagName === "img" || tagName === "source") {
      const src = attr(attrs, "src") || attr(attrs, "srcset");
      if (src) {
        const firstCandidate = src.split(",")[0].trim().split(/\s+/)[0];
        try {
          add(new URL(firstCandidate, baseUrl).href, "image", "element", {
            tag: tagName,
            attribute: "src",
          });
        } catch {
          // 忽略无法解析的引用
        }
      }
      continue;
    }

    if (tagName === "link") {
      const rel = (attr(attrs, "rel") || "").toLowerCase();
      const href = attr(attrs, "href");
      if (!href) {
        continue;
      }
      let absolute;
      try {
        absolute = new URL(href, baseUrl).href;
      } catch {
        continue;
      }
      if (rel.includes("font")) {
        add(absolute, "font", "element", { tag: "link", attribute: "href" });
      } else if (FONT_EXT.test(href)) {
        add(absolute, "font", "element", { tag: "link", attribute: "href" });
      } else if (rel.includes("icon") || IMG_EXT.test(href)) {
        add(absolute, "image", "element", { tag: "link", attribute: "href" });
      }
      continue;
    }

    const styleAttr = attr(attrs, "style");
    if (styleAttr) {
      for (const ref of scanCssText(`x{${styleAttr}}`, baseUrl)) {
        add(ref.url, ref.type, "style-attribute", {
          tag: tagName,
          attribute: "style",
        });
      }
    }
  }

  const styleBlockPattern = /<style[^>]*>([\s\S]*?)<\/style>/gi;
  let styleMatch;
  while ((styleMatch = styleBlockPattern.exec(html)) !== null) {
    for (const ref of scanCssText(styleMatch[1], baseUrl)) {
      add(ref.url, ref.type, "style-block");
    }
  }

  // @font-face 中 src: local(...) 不算远程资源，但要保证自定义字体名被识别。
  const familyPattern = /@font-face\s*{[^}]*font-family\s*:\s*['"]?([^;'"}]+)['"]?/gi;
  let familyMatch;
  while ((familyMatch = familyPattern.exec(html)) !== null) {
    classifyFontFamily(familyMatch[1].trim());
  }

  return [...resources.values()];
}

// 汇总某份内容涉及的 (域名, 类型) 组合，供 UI 生成放行开关。
export function summarizeDomains(resources) {
  const groups = new Map();
  for (const resource of resources) {
    const key = `${resource.domain}|${resource.type}`;
    if (!groups.has(key)) {
      groups.set(key, { domain: resource.domain, type: resource.type, count: 0 });
    }
    groups.get(key).count += 1;
  }
  return [...groups.values()].sort((a, b) =>
    a.domain.localeCompare(b.domain) || a.type.localeCompare(b.type));
}
