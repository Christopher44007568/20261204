# 20261204

Repository initialized for 20261204.

# 沙箱下载审批网关

隔离沙箱产生的 Blob 下载不会直接生成可点击的 `blob:` 地址，而是先被 shim
拦截，转交宿主做 MIME、大小、来源、摘要四项校验与人工审批，只有在用户允许
（或重命名后允许）才生成受控对象地址并执行唯一一次下载动作。

## 组成

- `cmd/gateway`：Go 数据服务入口，同时托管 `web/` 静态演示页。
- `internal/policy`：MIME、大小、来源、摘要四维策略校验，一次返回全部违规项。
- `internal/api`：HTTP 处理器、结构化失败响应、带超时预算的上游检查与可复现的模拟上游。
- `web/js/sandbox`：沙箱内 shim，包装 `URL.createObjectURL`，把 Blob 下载转为审批请求。
- `web/js/host`：宿主网关、审批记录存储、受控对象 URL 注册表、数据服务客户端、审批 UI。
- `web/test`：基于 `node:test` 的单元测试与对接真实 Go 服务的集成测试。

## 运行

```bash
go run ./cmd/gateway
# 打开 http://localhost:8080
```

可用环境变量（含默认值）：

- `GATEWAY_ADDR`（`:8080`）、`WEB_DIR`（`web`）
- `ALLOWED_MIMES`、`ALLOWED_ORIGINS`、`MAX_DOWNLOAD_BYTES`、`REQUIRE_DIGEST`
- `UPSTREAM_TIMEOUT`（`500ms`）：上游检查的死线预算

## 测试

```bash
go test ./...
cd web && npm test
# 对接已运行的 Go 服务
GATEWAY_BASE_URL=http://localhost:8080 node --test test/integration.test.js
```

## 审批流程

1. 沙箱代码调用 `URL.createObjectURL(blob)` 时只拿到 `pending-download:` 占位令牌，
   不存在可点击的 `blob:` 地址；锚点点击被捕获阶段拦截。
2. shim 计算 SHA-256 后通过 `postMessage` 把 Blob 与元数据发给宿主。
3. 宿主核对消息来源 frame 与 origin，再调用 Go 服务复核 MIME、大小、来源、摘要。
4. Go 服务策略通过后执行带死线的上游检查；任何失败返回统一的结构化错误信封。
5. 审批 UI 展示四项信息，用户选择允许、重命名或阻止。
6. 仅在允许/重命名后由 `ObjectUrlRegistry` 重新生成受控对象地址，并执行一次下载。
7. 关闭或重建沙箱会撤销该沙箱的全部对象 URL、清除记录并释放消息监听。

## 需求对照

- 未获批不创建可点击对象 URL：shim 用占位令牌取代 `blob:`，宿主在审批后才 mint URL。
- 关闭/重建释放全部临时 URL 与监听：`closeSandbox`、`rebuildSandbox`、`destroy`。
- 审批前先核对 MIME、大小、来源、摘要：`internal/policy` 与宿主来源校验。
- 允许后重新生成受控地址：`ObjectUrlRegistry.mint` 只在决策后调用。
- 重复审批同一请求只产生一次下载：内容指纹去重 + `downloadActionTaken`/`downloadedKeys` 双保险。
- Go 失败响应可定位超时：`FailureResponse` 含 `code/upstream/timeout/elapsedMs/elapsedUs/retryable`。
- 快速切换审批目标时旧记录锁定、任务继续：`ApprovalStore.sealTarget` 冻结用户操作，
   后台状态以 append-only 方式继续更新。

## 超时演示

请求 ID 包含 `upstream-timeout` 时模拟上游会睡眠 5 秒，而服务死线默认 500ms，
因此返回 HTTP 504 与 `code=upstream_timeout`，可直接在演示页“触发上游超时”按钮复现。
