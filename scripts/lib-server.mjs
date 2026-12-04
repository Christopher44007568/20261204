import { execSync, spawn } from "node:child_process";
import net from "node:net";
import path from "node:path";
import { fileURLToPath } from "node:url";

export const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");

export function freePort() {
  return new Promise((resolve, reject) => {
    const probe = net.createServer();
    probe.listen(0, "127.0.0.1", () => {
      const port = probe.address().port;
      probe.close(() => resolve(port));
    });
    probe.on("error", reject);
  });
}

/** 构建并启动 Go 接口桩服务器，等待 /api/health 就绪。 */
export async function startServer({ build = true } = {}) {
  if (build) {
    execSync("go build -o artifacts/h2m-e2e-server .", {
      cwd: REPO_ROOT,
      stdio: "inherit",
      env: process.env,
    });
  }
  const port = await freePort();
  const child = spawn(path.join(REPO_ROOT, "artifacts", "h2m-e2e-server"), {
    cwd: REPO_ROOT,
    env: { ...process.env, HOST: "127.0.0.1", PORT: String(port) },
    stdio: ["ignore", "pipe", "pipe"],
  });
  let logs = "";
  child.stdout.on("data", (chunk) => { logs += chunk.toString(); });
  child.stderr.on("data", (chunk) => { logs += chunk.toString(); });

  const base = `http://127.0.0.1:${port}`;
  const deadline = Date.now() + 20000;
  let healthy = false;
  while (Date.now() < deadline) {
    try {
      const resp = await fetch(`${base}/api/health`);
      if (resp.ok) {
        const info = await resp.json();
        if (info.ok) { healthy = true; break; }
      }
    } catch {
      // 服务器尚未监听
    }
    await new Promise((resolve) => setTimeout(resolve, 150));
  }
  if (!healthy) {
    child.kill("SIGKILL");
    throw new Error(`服务器在 20s 内未就绪。日志:\n${logs}`);
  }
  return {
    base,
    port,
    child,
    logs: () => logs,
    stop: () => {
      try { child.kill("SIGTERM"); } catch { /* 已退出 */ }
    },
  };
}

/** 简单断言收集器。 */
export function createChecks() {
  const results = [];
  return {
    check(name, cond, extra = "") {
      results.push({ name, ok: Boolean(cond), extra: extra ? String(extra) : "" });
      console.log(`${cond ? "PASS" : "FAIL"}  ${name}${extra ? ` — ${extra}` : ""}`);
    },
    results,
    failed() { return results.filter((r) => !r.ok); },
  };
}
