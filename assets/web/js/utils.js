export function escapeHTML(value) {
  return String(value ?? "").replace(/[&<>"']/g, (char) => ({
    "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
  }[char]));
}

export function shortId(id, tail = 10) {
  const value = String(id || "");
  if (value.length <= tail) return value;
  return value.slice(-tail);
}

export function shortRequest(id) {
  const value = String(id || "");
  if (value.length <= 18) return value;
  return value.slice(0, 7) + "…" + value.slice(-8);
}

export function timeAgo(value) {
  const then = typeof value === "number" ? value : Date.parse(value);
  if (!Number.isFinite(then)) return "now";
  const seconds = Math.max(0, Math.round((Date.now() - then) / 1000));
  if (seconds < 5) return "just now";
  if (seconds < 60) return `${seconds}s ago`;
  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) return `${minutes}m ago`;
  return `${Math.floor(minutes / 60)}h ago`;
}

export function sleep(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

export function defaultPayload(type, instance) {
  switch (type) {
    case "counter:increment": return { by: 1 };
    case "counter:reset": return {};
    case "theme:set": return { hue: 198 };
    case "pulse:start":
    case "pulse:stop": return {};
    case "note:add": return { text: `Host note for ${instance.label}` };
    case "note:copy":
    case "note:clear": return {};
    case "chaos:throw":
    case "chaos:normal":
    case "chaos:loop": return {};
    default: return {};
  }
}

export function permissionsLabel(permissions) {
  if (!permissions || !permissions.length) return "no grants";
  return permissions.join(" · ");
}

export function pluginById(plugins, id) {
  return plugins.find((plugin) => plugin.id === id) || null;
}

export function truncate(text, size = 160) {
  const value = String(text ?? "");
  return value.length <= size ? value : value.slice(0, size) + "…";
}

export function severityOf(evidence) {
  if (evidence.kind === "stale_reply_ignored") return "stale";
  if (evidence.kind === "fault" || evidence.kind === "panic") return "fault";
  if ((evidence.status || 0) >= 500) return "error";
  if ((evidence.status || 0) >= 400) return "warn";
  return "ok";
}

export function pretty(value) {
  try {
    return JSON.stringify(value, null, 2);
  } catch {
    return String(value);
  }
}
