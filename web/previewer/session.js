// 单份文档的放行状态。切换文档时应新建 Session，
// 因此放行集合天然不会持久影响其他文档。

import { domainOf } from "./scanner.js";

export function keyOf(domain, type) {
  return `${domain}|${type}`;
}

export class PreviewSession {
  constructor(documentId) {
    this.documentId = documentId;
    this.allowed = new Set();
  }

 isAllowed(url, type) {
    const domain = domainOf(url);
    if (!domain) {
      return false;
    }
    return this.allowed.has(keyOf(domain, type));
  }

  // 放行某个域名下的某一类资源；同一域名的其他类型不受影响。
  // 返回受影响且状态确实发生变化的资源，供处理器做增量更新。
  allow(domain, type, resources) {
    const key = keyOf(domain, type);
    if (this.allowed.has(key)) {
      return [];
    }
    this.allowed.add(key);
    return resources.filter((resource) =>
      resource.domain === domain && resource.type === type);
  }

  // 取消放行：返回需要重新阻断（关闭已打开入口）的资源。
  revoke(domain, type, resources) {
    const key = keyOf(domain, type);
    const wasAllowed = this.allowed.has(key);
    this.allowed.delete(key);
    // 即使此前没有规则级放行（例如只做过单次重载），也要返回匹配资源，
    // 让处理器关闭已经打开的外部资源入口。
    return resources.filter((resource) =>
      resource.domain === domain && resource.type === type);
  }

  snapshot() {
    return [...this.allowed];
  }
}
