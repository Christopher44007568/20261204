// 测试用渲染器：记录每次调用，验证处理器确实只动目标资源。

export class FakeRenderer {
  constructor() {
    this.calls = [];
  }

  block(resource) {
    this.calls.push({ action: "block", id: resource.id });
  }

  open(resource, options = {}) {
    this.calls.push({ action: "open", id: resource.id, oneOff: !!options.oneOff });
  }

  close(resource) {
    this.calls.push({ action: "close", id: resource.id });
  }

  markError(resource, error) {
    this.calls.push({ action: "markError", id: resource.id, error });
  }

  ids(action) {
    return this.calls.filter((call) => call.action === action).map((call) => call.id);
  }
}

export function controllableLoader() {
  const results = new Map();
  const calls = [];
  const loader = async (resource) => {
    calls.push(resource.id);
    if (results.has(resource.id)) {
      return results.get(resource.id);
    }
    return false;
  };
  loader.setResult = (id, value) => results.set(id, value);
  loader.calls = calls;
  return loader;
}
