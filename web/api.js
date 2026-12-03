// Go 数据模拟器客户端：每次请求携带 X-Request-Id，响应中保留原请求身份。

let counter = 0;

export function nextRequestId() {
  counter += 1;
  return `web-${Date.now().toString(36)}-${counter}`;
}

// 按版本号向数据模拟器请求结构化数据；失败时返回 { ok:false, error }。
export async function fetchVersion(datasetId, version) {
  const requestId = nextRequestId();
  try {
    const resp = await fetch(`/api/datasets/${datasetId}/versions/${version}`, {
      headers: { "X-Request-Id": requestId },
    });
    const env = await resp.json();
    return {
      ok: resp.ok && env.ok,
      requestId: env.requestId,
      identityPreserved: env.requestId === requestId,
      data: env.data || null,
      error: env.error || null,
    };
  } catch (err) {
    // 模拟器未启动时回退到浏览器内样例数据之外的明确错误。
    return { ok: false, requestId, identityPreserved: false, data: null, error: String(err) };
  }
}
