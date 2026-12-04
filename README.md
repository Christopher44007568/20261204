# iframe 插件消息协议测试台（ipb-bench）

一个零第三方 Go 依赖、原生 ESM 前端的本地测试台：用户自定义请求/响应 JSON Schema，
向真实沙箱 iframe 插件发送本地模拟消息，演练并裁决**超时、乱序、重复、过期、权限**行为；
Schema 变更后旧样例自动进入兼容性检查；测试结论按“最近确认”为准，过滤/恢复不改变当前结论。

所有测试消息只在浏览器父页面与 `<iframe sandbox="allow-scripts">` 之间通过 `postMessage`
流转，不发起任何外部网络请求。Go 服务**只**提供协议消息样例与超时记录（只读数据 + 静态托管），
身份隔离、超时、去重、权限与 Schema 裁决全部在前端 `ProtocolGuard` 完成。

## 运行

```bash
go run .                 # 默认 http://127.0.0.1:18014/
# 可选：-addr :19000 或环境变量 BENCH_ADDR / PORT
```

打开 `http://127.0.0.1:18014/` 即可。Go 启动后前端顶栏会显示
“Go 数据服务在线 · 样例 9 · 超时记录 4”；若 Go 未启动，页面会使用内置兜底样例并明确标红提示。

## 测试

```bash
go test ./...            # Go 数据与 HTTP/嵌入资源测试
npm test                 # Node 核心裁决测试（12 项，node --test）
node tests/e2e-scenarios.cjs   # 可选 Playwright 浏览器 E2E（需自行安装 playwright）
```

核心纯逻辑位于 `assets/web/js/core/`（无 DOM 依赖，可被 Node 直接测试）：

- `schema.mjs`：JSON Schema 子集校验 + 旧样例兼容性检查。
- `guard.mjs`：协议裁决状态机（请求身份表、超时、去重、权限）。
- `protocol.mjs`：信封常量、默认/严格 Schema、场景元数据。

## 功能与需求对应

| 需求 | 实现位置与行为 |
| --- | --- |
| 定义请求/响应 Schema | 「请求 / 响应 Schema」视图两个 JSON 编辑器，支持 type/required/properties/enum/additionalProperties；应用即推进协议版本 |
| 发送本地模拟消息 | 「协议测试台」表单 + 沙箱 iframe（`assets/web/plugin/bench-plugin.html`）真实 `postMessage` 往返 |
| 观察超时/重复行为 | 五个一键场景 + 实时消息流、待处理请求倒计时表、动作执行记录、实时超时表 |
| 乱序响应按请求身份隔离 | `Guard.receive` 以 `requestId` 关联；A/B 并发时 B 先到匹配 B、A 后到匹配 A，负载不串用 |
| 乱序/过期响应必须拒绝 | 已完成身份的额外响应 → `stale-response`；超时身份的迟到响应 → `expired-request`；无身份 → `unknown-request` |
| 重复响应不能再次执行 | 以 `responseId` 去重，重复投递 → `duplicate-response`，`action` 事件只触发一次（动作流有计数证据） |
| 超时后重发生成新请求 | `Guard.resend`  mint 新 `requestId` 并记录 `resentFrom`；旧身份保持过期，迟到响应继续被拒；待处理表每行有「重新发送（新请求）」 |
| 权限判定在前端 | 角色 viewer/operator/admin × 消息类型权限表；viewer 发 `plugin.admin.reset` 在本地被 `permission-denied` 拦截，消息不进入 iframe |
| Schema 变化后旧样例兼容性 | 应用 Schema 自动对 Go 9 条样例 + 本地保存样例重算；「载入协议升级 v2」使旧 v0.9 样例显示“不兼容”及字段级原因；恢复 v1 全部兼容 |
| Go 只提供样例与超时记录 | `internal/protocol/data.go` 纯种子数据；`internal/server` 仅 JSON 端点 + 嵌入静态资源，无任何裁决逻辑 |
| 消息不离开本地环境 | 仅请求同源 `127.0.0.1:18014` 资源；iframe 为 opaque origin 沙箱；E2E 网络审计断言无外部请求 |
| 过滤变化/恢复后以最近确认结论为准 | 「测试结论与过滤」顶部结论英雄区只取最近**确认**的结论（刷新后从 localStorage 恢复）；过滤只影响下方历史列表；「重置过滤 · 恢复完整视图」清空过滤并恢复 5/5 列表，英雄区不变 |

## 协议信封（ipb/v1）

```json
{ "channel": "ipb-protocol", "protocol": "ipb/v1", "kind": "request",
  "requestId": "req_0001_ab12", "messageType": "rpc.echo",
  "schemaVersion": "1.0", "payload": { "text": "你好" },
  "sentAt": 1733280000000, "timeoutMs": 1500 }
```

响应携带 `requestId`（关联键）与 `responseId`（去重键）。脚本化注入
（乱序/重复/过期/幽灵响应）由父页面经 `ipb-control` 通道命令 iframe 回发，
因此每条受测消息都真实跨越 iframe 边界。

## 目录

```
main.go                     # 入口（-addr / BENCH_ADDR / PORT）
internal/protocol/          # Go 只读样例与超时记录 + 测试
internal/server/            # HTTP 路由、JSON API、嵌入静态资源 + 测试
assets/assets.go            # //go:embed web
assets/web/index.html       # 单页测试台（5 个视图）
assets/web/styles.css
assets/web/js/core/         # schema / guard / protocol 纯逻辑
assets/web/js/plugin-peer.mjs      # 沙箱 iframe 内的模拟插件
assets/web/js/app/          # 状态、渲染、场景编排、DOM 装配
assets/web/plugin/bench-plugin.html
tests/protocol-core.test.mjs       # Node 核心测试
tests/e2e-scenarios.cjs            # 可选 Playwright 浏览器验收
```
