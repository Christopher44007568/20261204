# 编辑内容嵌入策略中心（embedpolicy）

面向文档编辑器的嵌入策略中心：对**视频占位、代码片段、图表组件、iframe** 四类嵌入，
按**嵌入编号**独立声明「允许来源 / 权限 / 降级文本」，并由 Go 数据模拟器承担
「编辑内容嵌入策略操作」的本地联调（延迟响应、请求级故障注入、`actionId` 幂等重试）。

纯 Go 标准库 + 原生 HTML/CSS/JS，**零第三方依赖、零外部网络请求**。

## 需求与实现对照

| 需求 | 实现位置与行为 |
| --- | --- |
| 新增编辑内容嵌入策略中心 | `static/index.html` 策略中心工作台；Go 单进程同时托管页面与模拟器 API（默认 `:18088`） |
| 四类嵌入声明来源、权限、降级文本 | `internal/policy/model.go` 的 `Declaration{Sources,Permissions,FallbackText}` 与按类型权限目录；每张卡片独立表单 + 「保存该嵌入声明」 |
| 文档关闭 iframe 后已有嵌入变静态占位、不执行 | 文档级开关 `iframeEnabled`；关闭后 iframe 嵌入经 `active → freezing → placeholder` 过渡，销毁运行时、替换为降级占位（`engine.go` 的 `placeholderTransition`） |
| 策略冲突定位到具体嵌入编号 | `Conflict.EmbedID` + 必含 `[EMB-xxx]` 的中文消息；冲突摘要、卡片冲突条、结果条目均显示编号并提供「定位嵌入」高亮滚动 |
| 每个嵌入声明独立保存，改策略只影响相关嵌入 | `save-declaration` 只写目标编号；响应只对受影响卡片做定向更新，其它卡片 DOM/状态不动（Go 测试断言其它声明深相等） |
| 关闭权限后先静止再替换占位 | 执行类权限（视频 `play`、代码 `execute`、图表 `render`、iframe `execute`）关闭触发两阶段计划：`freeze`（停留 550ms，拆除沙箱/停止播放）→ `placeholder`（渲染降级文本与原因） |
| 冲突策略指出具体嵌入 | 种子内置 `EMB-005` 来源不匹配；同批重复声明 `DUPLICATE_POLICY` 整组拒绝；非法来源 `BAD_SOURCE`；未知/错配权限；开关与执行授权矛盾 `IFRAME_SWITCH_OFF` |
| 导入文档不继承宿主旧权限 | `internal/policy/import.go` 的 `ImportDocument` 只从导入载荷构造新文档，宿主快照仅用于隔离报告；缺失权限按安全默认 `false`；UI 显示「导入隔离生效」横幅 |
| 重复同类动作结果区不把成功失败混成一个状态 | 每次 HTTP 尝试在结果区追加**独立条目**（进行中/成功/策略冲突/失败四种样式与文案），历史条目状态不可变；顶部状态行只描述最近一次 |
| 重试不产生重复副作用 | 客户端重试复用同一 `actionId`、尝试序号递增；模拟器按 `actionId` 缓存首次成功响应并重放同一 `effectId/seq`（`replayed:true`）；前端台账按 `effectId` 去重，重放只加标注 |
| Go 数据模拟器提供延迟、只作用于当前请求 | `simulator.go`：延迟由请求 `delayMs` 决定（UI 默认 650ms，夹紧 0–4000ms）；故障由请求体 `sim.mode=fail` 携带，服务器无全局故障/延迟状态；唯一跨请求记录是有界幂等缓存 |

## 运行

```sh
go run .                 # 默认 http://localhost:18088 ，PORT=8080 go run . 可改端口
# 或
go build -o policycenter . && ./policycenter
```

打开 http://localhost:18088 即可使用。页面加载时从 `GET /api/bootstrap` 获取权威种子文档、
权限目录与导入样例；所有嵌入舞台均为本地模拟（不向声明来源发起真实请求）。

## 测试

```sh
go test ./...                       # 策略引擎 + 模拟器 HTTP 幂等/故障/契约 + 静态资源
node test/smoke.js                  # 零依赖 DOM 桩冒烟：37 项交互断言
node test/e2e.mjs                   # 可选：Playwright 真实浏览器 36 项端到端断言
                                    # （需先启动服务；自动使用本机 Chromium，可用 BASE_URL/CHROME_BIN 覆盖）
```

`test/e2e.mjs` 覆盖：初始四类卡片与 EMB-005 冲突占位、冲突定位、关权限两阶段降级、
失败注入→重试条目分离与 actionId 复用、导入隔离、修正来源恢复、文档级关 iframe、
全程零外部请求与无 JS 异常。

## 目录结构

```
main.go                  # 入口与路由装配（静态资源 + API）
simulator.go             # Go 数据模拟器：延迟、请求级故障、actionId 幂等缓存、副作用序号
internal/policy/
  model.go               # 类型、权限目录、默认降级文案、深拷贝/查找
  seed.go                # 种子文档（5 个嵌入，含 EMB-005 冲突）与导入样例
  source.go              # 来源解析/匹配（origin/域名/通配符，拒绝危险协议）与冲突模型
  engine.go              # 决策、冲突分析、两阶段过渡计划
  operation.go           # 统一操作契约与分发（校验/单存/批量/开关/导入/重置）
  import.go              # 导入文档隔离构造
  engine_test.go         # 规则层测试
simulator_test.go        # HTTP 模拟器测试
main_test.go             # 全路由与静态资源测试
static/                  # index.html / styles.css / app.js / favicon.svg
test/smoke.js            # Node DOM 桩冒烟
test/e2e.mjs             # Playwright 端到端（可选）
```

## 模拟器 API

- `GET /api/health` — 探活，返回 `scope:"request-scoped"`。
- `GET /api/bootstrap` — `{document, report, catalog, importSample, defaultDelayMs}`。
- `POST /api/policy/operations` — 统一策略操作，请求体：

```json
{
  "actionId": "act-xxxx",
  "action": "save-declaration",
  "delayMs": 650,
  "sim": { "mode": "ok" },
  "document": { "当前文档快照": "..." },
  "embedId": "EMB-004",
  "declaration": { "sources": ["https://..."], "permissions": { "execute": false }, "fallbackText": "..." },
  "items": [ { "embedId": "EMB-001", "declaration": {} } ],
  "iframeEnabled": false,
  "import": { "导入文档 JSON": "..." }
}
```

`action` 取值：`validate | save-declaration | apply-batch | set-iframe-switch | import-document | reset`。
`sim.mode="fail"` 可注入仅作用于当前请求的 5xx 故障（可用 `sim.status`/`sim.message` 覆盖）。

响应关键字段：`status`（`applied | conflict | imported | validated`）、`document`（操作后文档）、
`report`（全量决策与冲突）、`results[]`（逐嵌入 `status/message/decision/conflicts/transition`）、
`conflicts[]`（含 `embedId/code/message`）、`transitions[]`（两阶段步骤）、
`isolation`（导入隔离报告）、`effect`（`effectId/seq/changes`，同一 `actionId` 重放不变）、
`replayed`（幂等缓存命中）。契约错误返回 400/404；业务冲突仍是 HTTP 200 且 `status:"conflict"`。

冲突码：`BAD_SOURCE`（非法/危险来源）、`SOURCE_NOT_ALLOWED`（实际来源不在允许列表）、
`UNKNOWN_PERMISSION`、`PERM_NOT_APPLICABLE`、`IFRAME_SWITCH_OFF`（文档开关与嵌入执行授权矛盾）、
`DUPLICATE_POLICY`（同批同编号多条声明，整组跳过）、`EMBED_NOT_FOUND`、`INVALID_IMPORT`。

## 关键语义

- **编号锚点**：嵌入编号形如 `EMB-001`…`EMB-203`，所有冲突消息与结果行都携带编号；
  UI 的「定位嵌入」会滚动到对应卡片并加高亮。
- **两阶段降级**：策略判定嵌入不可执行且实例原为活动态时，先进入 `freezing`
  （拆除代码沙箱/停止播放、冻结动画、显示「已静止」遮罩，停留 550ms），再进入 `placeholder`
  （虚线占位卡 + 类型图标 + 该嵌入独立 `fallbackText` + 阻断原因）。已是占位的实例不重复动画。
- **安全默认**：权限缺失即 `false`；来源仅接受 `http/https` origin、裸域名与 `*.domain`
  （通配后缀必须含点），`javascript:`/`data:`/`vbscript:` 等直接判非法；前端代码运行在
  `sandbox="allow-scripts"` 的 opaque-origin iframe 中，经 `postMessage` 桥回传输出。
- **结果区状态分离**：结果列表按尝试追加，徽章四态互斥（进行中/成功/策略冲突/失败），历史条目不可变；
  失败条目带「重试」按钮，重试生成新尝试条目但沿用同一 `actionId`。右侧台账按 `effectId` 去重，
  重放只追加「幂等重放」标注，直观证明重试无重复副作用。
- **请求作用域模拟器**：模拟器不保存文档/权限状态，每次计算都基于请求内文档快照；
  故障与延迟随请求走，不会把服务器切成全局失败模式；`actionId` 缓存仅用于同一逻辑动作的重试去重（有界 128 条）。

## 关于 Playwright  E2E

`test/e2e.mjs` 为可选的真实浏览器自检，优先使用仓库 `node_modules` 中的 Playwright，
缺失时回退到本机 `/home/hj/pwtest/node_modules/playwright-core` 与已安装的 Chromium。
核心验收以 `go test ./...` 与零依赖的 `node test/smoke.js` 为准。
