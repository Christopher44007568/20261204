# iframe 插件权限矩阵（Go 本地 API + Web 控制台）

为 iframe 插件管理 **剪贴板 / 下载 / 存储 / 消息** 四类能力的权限矩阵。每个单元格同时呈现三层来源：
**默认（default）→ 继承（inherited，策略组/宿主）→ 显式覆盖（explicit，用户或导入）**，并给出最终允许/拒绝与原因。

核心安全与协作约束均已实现并由 `go test -race` 覆盖：

- 撤回一项权限后，矩阵单元格、Go 运行时网关与 sandboxed iframe 入口**立即失效**（轮询 + BroadcastChannel 跨入口同步）。
- 插件**重建生成新的权限身份（buildId/generation）**，旧构建的显式授权只归档、**不继承**。
- 配置可导出为 JSON 并再次导入；导入恢复完整策略分层，**来源（默认/继承/显式）保留**，并记录导入批次。
- 插件清单**未声明的能力一律拒绝**，即使宿主自身具备该能力、或继承策略提到了它；导入也不能绕过。
- Go 本地 API 的能力调用带单次超时；**超时只重放一次**，仍失败时返回结构化原因（错误码、原因、底层错误、尝试次数）。
- 未处理权限项进入评审队列，每项带稳定 `locator` 与结构化路由，可从矩阵、队列、深链接、其他标签页**再次定位**到具体插件 × 能力单元格；并行处理同一事项时首个处理者生效。

## 快速开始

```bash
go test ./...          # 领域规则 + HTTP + 超时重放 + 并发测试
go run .               # 启动本地 API 并嵌入托管 web/ 控制台
# 或
make run               # 等价于 go run .
```

默认监听 `http://127.0.0.1:8787`（可用 `PERM_ADDR=127.0.0.1:9000` 覆盖）。
打开浏览器访问 `http://127.0.0.1:8787/`：

- **权限矩阵**：5 个示例插件 × 4 能力；点击单元格查看三层来源级联与调用演练；行内“允许/撤回/×”直接写显式覆盖。
- **未处理项**：继承授权待复核、导入授权、运行异常均在队列中；“定位到矩阵”会跳转并高亮单元格。
- **iframe 入口演练**：真实 `<iframe sandbox="allow-scripts">` 加载 `web/plugin.html`，插件按钮经 `postMessage` 由宿主转发到 Go API；权限被撤回后按钮即时禁用。

导出/导入也可直接用 curl：

```bash
curl -o perm-config.json http://127.0.0.1:8787/api/config/export
curl -X POST http://127.0.0.1:8787/api/config/import \
  -H 'Content-Type: application/json' --data @perm-config.json
```

## 目录结构

```
main.go                  # 入口：//go:embed web，启动 HTTP 服务
internal/perm/
  model.go               # 类型、来源/状态常量、导出包结构
  store.go               # 并发安全存储、种子数据、策略求值、覆盖、重建
  review.go              # 未处理项队列、定位符、并行处理语义
  export.go              # 配置导出/导入与来源保留
  runtime.go             # 剪贴板/存储/消息/下载的服务端能力副作用
  invoke.go              # 超时边界 + 仅一次重放 + 结构化异常
  api.go / api_actions.go# HTTP 路由与处理器
  *_test.go              # 规则、HTTP、重放、并发与往返测试
web/                     # 零构建原生前端（控制台 + sandboxed 插件页）
  index.html styles.css app.js
  plugin.html plugin.js  # iframe 内插件运行时
Makefile
```

## 策略求值顺序

```
1. 插件 manifest.declared 不含该能力？ → deny，source=undeclared（不可被任何层放行）
2. 当前 buildId 上存在显式覆盖？       → 采用覆盖 decision，source=explicit
3. 插件绑定的策略组定义了该能力？       → 采用继承 decision，source=inherited
4. 系统默认表                           → source=default
```

显式覆盖按 `(pluginId, buildId, capability)` 键控；重建更换 `buildId` 后新身份查不到旧覆盖。

## HTTP API（均为本地 JSON）

| 方法与路径 | 说明 |
| --- | --- |
| `GET /api/health` | 健康检查与当前 revision |
| `GET /api/state` | 轻量轮询：`revision`、待处理项数（供多入口同步） |
| `GET /api/capabilities` | 四类能力与中英文标签、来源枚举 |
| `GET /api/host` | 宿主自身具备的能力（不参与插件放行） |
| `GET /api/matrix` | 完整矩阵：插件、20 个单元格（含三层级联、locator） |
| `GET /api/plugins` / `GET /api/plugins/{id}` | 插件清单与当前构建；单插件含其单元格 |
| `GET /api/plugins/{id}/builds` | 构建身份历史（含归档） |
| `POST /api/plugins/{id}/rebuild` | 重建：新 buildId/generation，归档旧显式规则 |
| `PUT /api/plugins/{id}/permissions/{cap}` | 写显式覆盖，body `{"decision":"allow|deny","reason":""}` |
| `POST /api/plugins/{id}/permissions/{cap}/revoke` | 撤回（写显式 deny），入口立即失效 |
| `DELETE /api/plugins/{id}/permissions/{cap}` | 清除显式覆盖，回到继承/默认 |
| `POST /api/plugins/{id}/capabilities/{cap}/invoke` | 能力网关：权限检查 → 超时调用 → 超时重放一次 |
| `GET /api/runtime/downloads/{id}` | 网关生成的下载凭证文件 |
| `GET /api/runtime/messages` | 插件 postMessage 日志 |
| `GET /api/review-items?status=open\|all\|resolved\|dismissed` | 未处理项队列 |
| `GET /api/review-items/{id}` | 单个事项 |
| `POST /api/review-items/{id}/resolve` | 处理事项，可选 body `{"decision":"allow|deny"}` 同时写矩阵 |
| `POST /api/review-items/{id}/dismiss` | 忽略事项 |
| `GET /api/locate?itemId=` 或 `?pluginId=&capability=` | 返回稳定路由与 hash 定位符 |
| `GET /api/config/export` | 导出权限配置 JSON（含分层与矩阵快照） |
| `POST /api/config/import` | 导入配置 JSON，返回 `ImportReport`（来源计数/告警/批次） |

### 调用网关与超时重放

`invoke` 请求体：

```json
{ "payload": { "text": "..." }, "fault": "timeout_once", "timeoutMs": 120 }
```

`fault` 取值：`ok`（真实执行副作用）、`timeout_once`（首次超时、重放成功）、
`timeout_always`（两次均超时）、`error`（插件异常，不触发重放）。

成功响应含 `attempts`、`replayed`、`durationMs`、`result`；失败返回非 2xx 与结构化 `error`：

- `403 undeclared_capability`：清单未声明（原因说明宿主能力不自动放行）。
- `403 permission_denied`：被撤回/策略拒绝，`source` 指出来源层。
- `504 capability_timeout`：重放一次后仍超时，含 `reason` 与 `lastError`。
- `502 capability_error` / `call_canceled`：其他异常及原因。

终端失败会自动生成一条 `runtime_incident` 未处理项，其 `locator` 指回对应矩阵单元格。

## 多入口并行与再次定位

- 每个矩阵单元格的规范定位符为 `#/matrix/<pluginId>/<capability>`；每个评审事项有
  `id` 与 `locator`（如 `review:notes:storage:inherited`）。
- 控制台使用 hash 路由：`/`、`#/matrix/exporter/download`、`#/review/<itemId>` 均可直接打开并定位/高亮。
- 同一浏览器多标签通过 `BroadcastChannel('perm-matrix-sync')` 即时同步，另有 2s `/api/state`
  轮询与窗口聚焦刷新兜底；任一入口撤回/处理后，其他入口的矩阵、队列与 iframe 状态随之更新。
- 存储层全部方法加锁；评审事项处理为“首个调用者生效”，并行重复处理返回 `changed:false`，
  `go test -race ./...` 覆盖 16 并发处理同一事项与 32 并发矩阵写入。

## 验证

```bash
gofmt -w .
go vet ./...
go test -race ./...
```

浏览器端冒烟（Playwright + 缓存 Chromium，可选）覆盖：矩阵 20 单元格与四种来源徽标、
撤回后 iframe 按钮禁用、深链接高亮、评审定位、超时重放 UI、导出下载与重建新构建。

## 设计说明与边界

- 数据默认存内存并以确定性种子初始化；`web/` 通过 `go:embed` 编入二进制，单文件即可运行。
  跨重启的配置留存由“导出/导入”承担（也是需求规定的持久化路径）。
- 示例中的继承策略 `workspace-trusted` 模拟宿主/策略组授权；它只对插件**已声明**的能力生效。
- iframe 使用 `sandbox="allow-scripts"`（无 `allow-same-origin`），插件页不直接访问宿主 API，
  所有能力调用经父页面中继到 Go API，权限判定以服务端矩阵为唯一权威。

Repository initialized for 20261204.
