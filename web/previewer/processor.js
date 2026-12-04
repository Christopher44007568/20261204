// 增量处理器：放行规则变更后只重新处理受影响资源。
// 渲染细节通过 Renderer 接口注入，便于在 Node 下做无 DOM 测试。

import { PreviewSession } from "./session.js";

export const STATE = Object.freeze({
  BLOCKED: "blocked",   // 展示占位与来源域名，外部入口关闭
  OPEN: "open",         // 外部资源入口已打开
  ERROR: "error",       // 单次重载失败，占位与来源仍然保留
});

export class PreviewProcessor {
  constructor({ documentId, resources, renderer, loader }) {
    this.documentId = documentId;
    this.resources = resources;
    this.renderer = renderer;
    this.loader = loader;
    this.session = new PreviewSession(documentId);
    this.states = new Map();
    this.oneOff = new Set();
    this.byId = new Map(resources.map((resource) => [resource.id, resource]));
  }

  // 默认全部阻断：只渲染占位和来源域名，不建立任何外部连接。
  initialize() {
    for (const resource of this.resources) {
      this.states.set(resource.id, STATE.BLOCKED);
      this.renderer.block(resource);
    }
  }

  allowDomainType(domain, type) {
    const affected = this.session.allow(domain, type, this.resources);
    for (const resource of affected) {
      if (this.states.get(resource.id) !== STATE.OPEN) {
        this.states.set(resource.id, STATE.OPEN);
        this.renderer.open(resource);
      }
    }
    return affected.map((resource) => resource.id);
  }

  // 取消放行会关闭已打开的外部资源入口（含此前单次重载打开的入口）。
  revokeDomainType(domain, type) {
    const affected = this.session.revoke(domain, type, this.resources);
    for (const resource of affected) {
      if (this.states.get(resource.id) !== STATE.BLOCKED) {
        this.states.set(resource.id, STATE.BLOCKED);
        this.oneOff.delete(resource.id);
        this.renderer.close(resource);
      }
    }
    return affected.map((resource) => resource.id);
  }

  // 重新加载单个被阻断资源：只更新目标占位，不改动放行集合。
  // 失败时保留占位与已展示的来源域名，仅叠加错误提示。
  async reloadOne(resourceId, options = {}) {
    const resource = this.byId.get(resourceId);
    if (!resource) {
      return { ok: false, reason: "unknown-resource" };
    }
    if (this.states.get(resourceId) === STATE.OPEN) {
      return { ok: true, id: resourceId, reused: true };
    }
    let ok = false;
    let error = null;
    try {
      const loader = options.loader || this.loader;
      ok = await loader(resource);
    } catch (err) {
      error = err && err.message ? err.message : String(err);
    }
    if (ok) {
      this.states.set(resourceId, STATE.OPEN);
      this.oneOff.add(resourceId);
      this.renderer.open(resource, { oneOff: true });
      return { ok: true, id: resourceId };
    }
    this.states.set(resourceId, STATE.ERROR);
    // 关键：失败不能擦除已展示来源，错误信息叠加在原占位之上。
    this.renderer.markError(resource, error);
    return { ok: false, id: resourceId, error };
  }

  getState(resourceId) {
    return this.states.get(resourceId);
  }
}
