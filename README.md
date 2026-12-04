# 离线 HTML 内容包阅读器

从零实现的离线多页 HTML 内容包阅读器：Go 标准库提供宿主页面、**映射网关**与可脚本化的
**失败响应服务**；原生 ES Module 宿主把内容包页面放进最小权限的沙箱隔离区；目录导航、
滚动恢复、外部链接确认、缺失资源停留、存储隔离与“迟到结果并列对照”全部有确定性实现与
自动化测试。**全程不访问外部网络**（外部链接只在用户确认后由宿主新标签页打开）。

## 需求落点

| 任务要求 | 实现位置与行为 |
| --- | --- |
| 从本地内容包读取多页文档 | `pack/pack.json` 声明 6 个页面；`internal/pack/pack.go` 加载清单、排序、建索引 |
| 通过映射的资源访问页面 | 逻辑路径 → 包内磁盘文件的映射表；网关路由 `/__pack/page/{id}` 与 `/__pack/m/{logical...}`，只放行映射键 |
| 在隔离区展示 | `web/index.html` 的 `<iframe sandbox="allow-scripts">`（无 `allow-same-origin/top-navigation/popups/forms`）；`web/bridge.js` 注入页面 |
| 外部链接只生成待确认提示 | 桥接捕获拦截所有链接 → 宿主 `#extModal` 确认队列；取消停留、确认才 `window.open` |
| 阻止跳出边界 / 读取包外资源 | iframe 沙箱 + 包响应 CSP（`connect-src 'none'`、`script/style/img-src 'self'`）+ 网关 allowlist + 桥接分类，四层拦截 |
| 目录导航返回后滚动位置恢复 | `web/host-core.mjs` 的 `createScrollMemory` 按页保存 `scrollY/ratio`；载入后宿主发 `reader:restore-scroll` |
| 跨页导航由宿主控制 | 帧内链接只发 `reader:link` 消息；宿主 `openPage()` 做预检、导航纪元、iframe 切换与恢复 |
| Go 响应服务提供失败响应、可重复测试 | `internal/responsesvc`（规则/次数/延迟/脚本/重放/审计）+ `/__api/fault/*` + 宿主测试控制台 |
| 发现缺失资源停在当前页 | 导航前 GET 预检；404/5xx/网络错误时不改 `iframe.src`，横幅给出原因并标记目录项 |
| 返回目录恢复阅读位置 | “返回目录”切目录总览，恢复目录滚动与卡片进度；再次进入同页精确恢复滚动 |
| 内容页崩溃不污染宿主存储 | 沙箱不授予 `allow-same-origin`，内容页为不透明源；宿主存储独立且读写有 try/catch，崩溃后做完整性校验 |
| 迟到结果两处不一致并列展示原因 | `createResultCoordinator` 纪元校验 + `#resultCompare` 双卡片；冲突时左右并列本地/迟到结果与原因；过期迟到结果丢弃并记日志 |

## 快速开始

要求 Go 1.24+（本机 Go 1.27 验证）、Node 20+（仅跑核心测试与可选 E2E）。无第三方 Go 依赖。

```sh
go run .                                  # 默认 127.0.0.1:18106，内容包 ./pack
# 打开 http://127.0.0.1:18106/

go build -o /tmp/offline-reader .
/tmp/offline-reader -addr 127.0.0.1:18106 -pack ./pack
```

参数与环境变量：

| 参数 | 环境变量 | 默认 | 说明 |
| --- | --- | --- | --- |
| `-addr` | `READER_ADDR` | `127.0.0.1:18106` | 仅监听回环地址 |
| `-pack` | `READER_PACK` | `./pack` | 内容包目录（含 `pack.json`；找不到时向上查找 `pack/`） |
| `-late-delay` | `READER_LATE_DELAY_MS` | `450` | 健康迟到结果的模拟延迟 |
| `-fault-target` 等 | `READER_FAULT_*` | 空 | 启动即武装一条故障规则，便于CI固定场景 |

## 内容包格式

`pack/pack.json` 是映射清单：`pages[]` 声明 `id/title/logical/file/order/fixture`，
`assets{逻辑路径: 磁盘文件}` 声明资源映射。示例中逻辑名 `assets/reader.css` 实际映射到
`assets/reader.v1.css`，页面引用稳定逻辑名即可，换版本只改映射。

```text
pack/
├── pack.json                 # 映射清单（页面 + 资源）
├── content/01-home.html ...  # 5 个真实文档页
├── content/99-missing-target.html   # 故意不存在：缺失资源夹具
└── assets/reader.v1.css、diagram.svg、lab.js
```

目录中 6 个目录项里，`测试夹具 · 缺失映射资源`（`missing`）的映射目标文件故意缺失，
用于一键复现“发现缺失资源时停在当前页”。`security-lab` 页提供越界实验按钮，
`late-result` 页提供迟到不一致对照演示。

## 代码结构

```text
main.go                  # 入口、flags/env、go:embed web、pack 目录解析
internal/pack/           # 清单模型、映射索引、路径安全、本地映射结果与指纹
internal/responsesvc/    # 失败响应服务：故障规则/脚本/重放、迟到结论、审计环
internal/web/            # HTTP 路由、映射网关、HTML 桥接注入、安全头、控制 API
web/index.html           # 宿主外壳：目录侧栏、隔离区、结果对照、测试控制台、确认弹窗
web/host.css             # 宿主样式
web/host-core.mjs        # 纯状态机：链接分类、滚动记忆、导航纪元、结果协调、队列、偏好存储
web/host.js              # DOM 胶水：渲染、导航预检、postMessage 路由、弹窗、对照渲染
web/console.js           # 测试控制台接线（故障表单、日志/审计轮询）
web/bridge.js            # 注入到内容页的桥接：链接拦截、滚动上报、恢复命令、错误上报
web/tests/host-core.test.mjs  # 18 个 Node 状态机测试
scripts/check.sh         # gofmt + vet + go test -race + node 测试
scripts/run-e2e.sh       # 构建并运行 Playwright 46 项端到端检查
scripts/e2e-check.cjs    # Playwright 场景（自动使用 /home/hj/pwtest 的 Playwright）
```

## 运行时架构与安全边界

```text
浏览器宿主（可信源 http://127.0.0.1:18106/）
  ├─ 目录侧栏 / 目录卡片 / 工具栏 / 结果对照 / 测试控制台 / 外部确认弹窗
  └─ <iframe sandbox="allow-scripts"> 隔离区（不透明源）
        └─ 映射页面 /__pack/page/{id} 或 /__pack/m/{logical}
              └─ Go 映射网关：故障服务 → 映射 allowlist → 包内文件 → 注入 bridge.js + <base>
```

- **映射网关**：所有包请求先经过响应服务故障判定，再用 `pack.json` 映射表做精确键查找；
  逻辑路径经 `path.Clean` 归一，磁盘目标经 `filepath.Rel` 约束在内容包根内。未映射、
  穿越、目标缺失分别返回 `404 unmapped_resource / mapped_target_missing` 并写入审计。
- **沙箱**：iframe 只有 `allow-scripts`；内容页获得不透明源，无法访问宿主
  `localStorage`/Cookie，不能 `top.location` 跳出、不能弹窗、不能提交表单。
- **CSP**：包 HTML 响应下发
  `default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:;
  connect-src 'none'; object-src 'none'; base-uri 'self'; form-action 'none';
  frame-ancestors 'self'`；宿主 CSP 仅对可信宿主放开内联样式（进度条），脚本仍严格 `'self'`。
- **消息协议**：帧→宿主 `{__reader:true,type,...}`，宿主以 `event.source === iframe.contentWindow`
  为唯一权威校验（沙箱帧 `event.origin` 为 `"null"`）；宿主→帧 `{__readerHost:true,type,...}`。

## 关键行为流程

1. **打开页面**：目录/卡片/页内链接 → `openPage(id)` → 导航纪元 + `GET /__pack/page/{id}`
   预检 → 失败则 `handleNavFailure`（保持当前 `iframe.src` 与滚动，横幅+事件+目录红标）；
   成功才设置 iframe 地址、启动结果协调器、并行取本地结果与迟到结果。
2. **滚动恢复**：桥接节流上报 `scrollY/max`；宿主按页存入 `createScrollMemory` 并持久化到
   宿主 localStorage（`reader.host.prefs.v1`，try/catch 降级内存）；iframe `load` 后宿主
   发 `reader:restore-scroll`，桥接 `window.scrollTo` 并回 ack。
3. **外部链接**：桥接捕获阶段拦截点击并分类；跨源 http(s) → 外部确认队列；弹窗显示完整 URL，
   取消/关闭/Esc 都留在当前页，确认后宿主 `window.open(url,'_blank','noopener,noreferrer')`。
4. **迟到结果对照**：本地映射结果（含逻辑键、映射文件、字节数、SHA-256 前缀与原因）立即渲染；
   Go 响应服务按 `late-delay` 延迟返回复核结论。协调器用 epoch 丢弃旧页迟到结果；同页且
   状态不一致时 `#resultCompare[data-state=conflict]` 渲染左右两张卡片与各自原因，不自动选择。
5. **崩溃隔离**：内容页 `error/unhandledrejection` 经桥接上报，宿主显示隔离提示并执行
   宿主存储读写探针、检查污染键；内容页在不透明源内写 `localStorage` 会抛 SecurityError。

## HTTP API（Go 响应服务 + 网关）

| 方法 路径 | 说明 |
| --- | --- |
| `GET /`、`GET /__host/{name}` | 宿主外壳与前端资源（embed） |
| `GET /__api/health` | 健康检查 |
| `GET /__api/manifest` | 宿主用清单（页面顺序、逻辑路径、夹具标记） |
| `GET /__api/reading/local?page=id` | 本地映射结果：状态/原因/指纹 |
| `GET /__api/reading/late?page=id` | 响应服务迟到结论（默认延迟，可被脚本改为失败） |
| `GET /__api/fault` | 当前规则、剩余次数、脚本步数、审计计数 |
| `POST /__api/fault/arm` | 整体武装规则 `{rules:[{target,status,reason,times,delayMs}]}` |
| `POST /__api/fault/add` | 追加一条规则 |
| `POST /__api/fault/reset` | 清空规则与脚本 |
| `POST /__api/fault/replay` | 从头重放最近脚本 |
| `POST /__api/fault/config` | `{lateDelayMs}` 调整健康迟到延迟 |
| `POST /__api/fault/demo-late-mismatch` | 一键武装一次性 `late:<page>` 不一致脚本（默认 1200ms） |
| `GET /__api/audit` | 网关拒绝/故障触发/迟到结论/控制事件环形审计 |
| `GET /__pack/page/{id}` | 页面映射路由（HTML 注入桥接与 `<base>`） |
| `GET /__pack/m/{logical...}` | 映射命名空间（页面/资源统一入口） |

目标键：`page:<id>`、`logical:<path>`、`asset:<path>`、`late:<id>`、`*`。
`times:0` 表示无限触发；`times:N` 触发 N 次后耗尽；`delayMs` 在响应前睡眠，便于制造迟到。

## 测试与验证

```sh
bash scripts/check.sh          # gofmt 检查 + go vet + go test -race ./... + node 状态机测试
go test ./...                  # 仅 Go：映射、故障服务、HTTP 端到端（httptest）
node --test web/tests/*.test.mjs   # 18 项宿主纯逻辑测试
bash scripts/run-e2e.sh        # 构建 + Playwright 46 项浏览器场景（产物在 test-results/）
```

E2E 覆盖：目录渲染、沙箱属性与桥接、CSS 映射生效、两页滚动记忆与恢复（断言 `scrollY≈700`）、
进度条宽度、外部链接取消/确认（stub `window.open`）、缺失夹具停留、注入 503 停留与恢复、
安全实验台六类越界尝试、宿主存储无污染、审计拒绝、迟到冲突双卡片原因、跨页迟到丢弃、
测试控制台标签页。报告与截图写入 `test-results/e2e-report.json` 与 `test-results/*.png`。

## 手动重复测试剧本

1. `go run .` 后打开 <http://127.0.0.1:18106/>，目录应出现 6 项；点击“首页”进入隔离区。
2. 在首页滚动到中部 → 点左侧“快速开始”并滚动 → 点工具栏“返回目录” → 点“首页”卡片，
   滚动位置恢复；卡片显示阅读百分比。
3. 点首页外部链接 → 出现确认弹窗且隔离区不导航；“取消”留在原页；再点并“确认”，
   宿主新标签打开（自动化中以 `window.open` 桩捕获）。
4. 点目录“测试夹具 · 缺失映射资源” → 红色横幅给出缺失原因，iframe 仍停在首页，目录项标“失败 404”。
5. 打开“安全实验台”，依次点击六个按钮：顶层跳转被沙箱拦截（控制台可见
   `allow-top-navigation` 报错）、外部 fetch/图片被 CSP 拦截、未映射路径在 `/__api/audit`
   留下 `mapping-deny`、存储写入抛 SecurityError、崩溃上报且宿主存储探针正常。
6. 打开“迟到结果”页，默认两处一致；点工具栏“迟到不一致演示”（或页内按钮），约 1.2s 后
   对照区变红并左右并列两条原因。也可用 curl 复现：

```sh
curl -s -X POST localhost:18106/__api/fault/demo-late-mismatch \
  -H 'Content-Type: application/json' -d '{"page":"late","delayMs":1200}'
curl -s 'localhost:18106/__api/reading/late?page=late'
curl -s -X POST localhost:18106/__api/fault/reset
```

7. 迟到丢弃：控制台快捷按钮“当前页迟到 → 503（延迟 3s）”武装后打开迟到页，立刻切到首页；
   3 秒后事件日志出现 `late-dropped`，首页对照保持“两处一致”。

## 自动化驱动钩子

宿主暴露 `window.__READER__`：`openPage(id)`、`backToToc()`、`runLateDemo(pageId)`、
`resolveExternal('confirmed'|'canceled')`、`toggleConsole()`、`verifyHostStorage()` 与
`getState()`（当前页、协调器对照、滚动记忆、事件日志、外部队列、偏好）。关键 DOM 钩子：
`#tocList .toc-item[data-page-id]`、`.page-card[data-page-id]`、`#readerFrame`
（`sandbox="allow-scripts"`）、`#noticeBanner`、`#resultCompare[data-state]`、
`[data-result-card="local|late"]` 与 `#localReason/#lateReason`、`#extModal/#extUrl`、
`#eventLog`、`#auditLog`。

## 设计取舍

- Go 服务只监听回环、只服务本地映射包，不实现任何外部代理；故障服务与阅读结果服务是同一
  进程内的确定性组件，规则可序列化、可重放，保证测试可重复。
- 宿主状态机（`host-core.mjs`）不依赖 DOM，可在 Node 中完整单测；DOM 胶水只负责接线。
- 内容包文件保持为普通 HTML/CSS/JS，映射与桥接注入都在服务端完成；磁盘内容包不被修改。
