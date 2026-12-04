# HTML → Markdown 安全转换器（Go 接口桩 + 原生 ES Module 前端）

一个零外部依赖的全栈示例：**Go 标准库实现安全转换引擎与可取消接口桩**，
**原生 HTML/CSS/ES Module 页面**负责编辑、转换作业、同源预览与处置清单。
转换管线严格按需求分两阶段：先移除危险节点与不可见跟踪内容并逐条记录原因，
再映射标题、列表、表格、链接与代码块；预览由同一份 Markdown 源码直接渲染，
并做结构计数一致性校验。

## 需求与实现对照

| 需求点 | 实现位置 | 验证 |
| --- | --- | --- |
| 先移除危险节点与不可见跟踪内容，再做映射 | `internal/html2md/sanitize.go` 的 `clean → Convert` 两阶段 | `go test ./...`、`scripts/e2e-api.mjs` |
| 每个丢弃节点都有原因清单（码/中文原因/标签/CSS 路径/片段） | `DropRecord`（`report.go`），页面「节点处置清单」与「导出原因 JSON」 | UI e2e 断言 9 节点 + 1 属性记录、筛选 |
| 保留被删除节点的原因（全链路不丢失） | API 响应 `dropped`/`sanitizations` → `app.js renderDroppedList` → JSON 导出 | API/UI e2e、Go JSON 往返测试 |
| 映射标题/列表/表格/链接/代码块 | `convert.go`、`inline.go`（h1–h6、ul/ol 嵌套与 `start`、GFM 表格与对齐、链接协议白名单、围栏/行内代码） | Go 表驱动测试 + API e2e 37 项 |
| 链接与代码块语义不混淆 | 代码上下文走字面量输出（`codeBlock`/`literalCode`），代码内 `[x](y)`、`<a>` 不映射；链接文本内代码仍为行内代码 | `TestConvertLinkAndCodeSemanticsSeparate`、UI e2e |
| 转换后预览与 Markdown 源码语义一致 | `web/js/converter.js` 的 `renderMarkdownToHtml` + `checkPreviewConsistency`（源码结构计数 vs 预览 DOM 计数） | Node 测试 8 项、UI 徽标断言 `consistency.ok` |
| 用户取消转换恢复原 HTML | 可取消作业 `POST /api/convert/jobs/{id}/cancel`；前端取消时恢复 `htmlSnapshot` 与选区，保留上一次成功结果 | `TestJobCancel`、UI 取消场景 8 项断言 |
| 成功后预览与 Markdown 源码共同更新 | `app.js applyResult` 单次同步写入 `md-source` 与 `preview` | UI e2e 同源文本断言 |
| 再次转换同一结果不加倍转义 | 转换器是 HTML→MD 的纯函数，文本实体只解码一次、Markdown 特殊字符单次转义；重复同输入逐字节一致 | `TestConvertRepeatedSameInputStable`、API/UI 重复转换断言 |
| 新数据进入安全转换前暂存当前选择；Go 桩调用不改变页面选择 | `captureSelection/restoreSelection`（`converter.js`），转换前暂存 `selectionStart/End`，请求/渲染不触碰输入框值与焦点 | UI e2e 选区 12–28 往返不变、取消恢复 5–20 |
| Go 提供可预期接口结构，不改变页面选择 | `internal/server/server.go` 稳定 JSON 契约 + 作业轮询/取消；前端只经接口取结果 | `internal/server/server_test.go`、`e2e-api.mjs` |

## 目录结构

```
go.mod                          # module html2mdsafe（仅标准库，无第三方依赖）
main.go                         # 入口：//go:embed web，默认 127.0.0.1:18017
internal/html2md/
  node.go                       # 轻量 DOM 节点与查询
  parse.go                      # 容错 HTML 解析器（script/style 原始文本、畸形标签）
  sanitize.go                   # 危险/跟踪/不可见判定、属性净化、危险链接解包、原因记录
  escape.go                     # 单次 Markdown 转义、行首块标记保护、表格管道感知
  convert.go                    # 管线入口与块级映射（标题/列表/表格/代码块/引用/图片）
  inline.go                     # 行内映射（链接、行内代码、强调）
  report.go                     # 可预期响应结构与计数
  *_test.go                     # 引擎表驱动测试（含幂等/安全/语义隔离）
internal/server/
  server.go                     # HTTP 路由、同步转换、可取消作业存储、安全头/日志
  samples.go                    # /api/samples 内置边界样例
  server_test.go                # 契约、校验、作业成功/取消/404 测试
web/
  index.html                    # 三栏工作流页面（testid 齐全）
  styles.css                    # 响应式样式与 Markdown 预览排版
  assets/logo.svg               # 本地示例图片
  js/converter.js               # Markdown→HTML 安全预览渲染器 + 结构一致性 + 选择暂存
  js/app.js                     # 状态机：作业轮询、取消恢复、原子更新、清单/筛选/导出
test/markdown.test.js           # node:test 预览渲染与分析测试
scripts/
  lib-server.mjs                # e2e 共享：构建/启动 Go 服务、空闲端口、断言收集
  e2e-api.mjs                    # 37 项 API 端到端验收
  ui-e2e.mjs                     # 34 项 Playwright 浏览器验收（含截图）
  run-checks.sh                  # 一键全量验收
package.json
```

## 快速开始

```sh
# 启动服务（默认 http://127.0.0.1:18017，可用 PORT/HOST 覆盖）
go run .
# 或：go build -o h2m-server . && ./h2m-server

# 打开浏览器
open http://127.0.0.1:18017        # Linux: xdg-open
```

页面内置三个示例：**新闻文章**（常规映射）、**安全边界陷阱全集**
（脚本/样式/meta/base、javascript: 链接、1px 跟踪像素、display:none/visibility:hidden
跟踪节点、tracking 类名、iframe、onclick、表格代码管道、代码块内链接等）、
**转义幂等用例**。也可以直接粘贴任意 HTML，或用 `Ctrl/Cmd+Enter` 转换、`Esc` 取消。

## HTTP 接口（Go 接口桩的可预期结构）

所有响应均为 JSON；转换结果结构稳定，前端与外部验收都只依赖该契约。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/health` | 健康检查，返回 `engine: html2md-go-stub/1.0` |
| `GET` | `/api/samples` | 内置示例素材 |
| `POST` | `/api/convert` | 同步转换，请求 `{"html": "..."}`（空白返回 400 `html_required`） |
| `POST` | `/api/convert/jobs` | 创建可取消作业，`{"html":"...","delayMs":350}`（`delayMs` 夹取 0–2000），返回 `202 {jobId,status,pollUrl,cancelUrl}` |
| `GET` | `/api/convert/jobs/{id}` | 轮询作业：`queued/running/done/canceled/error`，`done` 时带完整 `result` |
| `POST` | `/api/convert/jobs/{id}/cancel` | 取消作业，返回 `{jobId,status:"canceled"}` |

`POST /api/convert` 的响应（节选）：

```json
{
  "ok": true,
  "engine": "html2md-go-stub/1.0",
  "markdown": "# 标题\n\n[链接](https://example.com)\n",
  "dropped": [
    {
      "id": "node-002",
      "kind": "node",
      "category": "dangerous",
      "reasonCode": "dangerous-script",
      "reason": "`<script>` 包含可执行脚本，转换前整体移除（脚本文本不会进入 Markdown）",
      "tag": "script",
      "path": "html > head > script",
      "snippet": "alert(1)"
    }
  ],
  "sanitizations": [
    { "id": "attr-001", "kind": "attribute", "category": "sanitized",
      "reasonCode": "removed-event-handler", "tag": "p", "attribute": "onclick" }
  ],
  "stats": { "droppedNodes": 9, "sanitizedAttrs": 1, "headings": 1, "tables": 1,
             "links": 2, "codeBlocks": 1, "reasonCounts": { "dangerous-script": 1 } },
  "warnings": [],
  "fingerprint": "sha256:..."
}
```

## 安全与语义规则

- **危险节点移除**：`script`、`iframe/frame`、`object/embed/applet`、内联 `svg`、
  `link/meta/base` 整体移除并记录原因；`style/template/title` 作为非正文移除。
- **不可见跟踪内容移除**：`hidden` 属性、内联 `display:none`、`visibility:hidden`、
  `opacity:0`、≤2px 的跟踪像素图片、class/id 含 `track/pixel/beacon/analytics/gtm`
  等标记的媒体节点、指向跟踪/采集端点的图片。
- **URL 协议白名单**：链接与资源仅允许 `http/https/mailto/tel/ftp`、相对路径、
  锚点与 `data:image/*`（仅图片）；`javascript:`/`vbscript:`/`file:`/`data:text/html`
  一律拦截。危险 `<a>` 解包保留可见文本并记录 `unsafe-url-scheme`；危险图片移除；
  `on*` 事件属性与危险 URL 属性被净化并留痕。
- **代码与链接隔离**：`pre>code` 输出围栏代码块（语言取自 `language-*`，围栏反引号
  按内容自适应加长），内部文本只做一次 HTML 实体解码，不做任何 Markdown/链接映射；
  行内 `` `code` `` 的反引号围栏按内容自适应；表格单元格只转义代码 span 之外的竖线。
- **防加倍转义**：解析器把 HTML 实体解码一次，序列化对 Markdown 特殊字符只转义一次；
  同一 HTML 重复转换结果逐字节相同；预览渲染器先转义 HTML 再做 Markdown 变换，
  代码 span 优先占位，预览中不可能执行注入脚本。
- **选择不被接口改变**：输入框是独立 `<textarea>`，转换流程只写 Markdown 源码框与
  预览区；转换前捕获选区，成功后仅在选区仍有效时还原范围与滚动，不抢夺焦点。

## 测试与验收

```sh
npm run check:js     # node --check 两个前端模块
npm test             # node:test：预览渲染、表格切分、一致性计数、防注入、幂等
go vet ./...
go test ./... -count=1 -race
node scripts/e2e-api.mjs   # 自动构建并随机端口启动 Go 服务，37 项 API 断言
node scripts/ui-e2e.mjs     # Playwright + 本机 Chromium，34 项浏览器断言与截图
bash scripts/run-checks.sh  # 以上全部顺序执行，任一失败即非零退出
```

Playwright 会依次尝试 `playwright-core`（含 `/home/hj/pwtest/node_modules`）与
本机 `/home/hj/.cache/ms-playwright/chromium-1255/chrome-linux64/chrome`，
也可用 `CHROME_PATH` 指定；设置 `BASE_URL` 后 e2e 脚本会复用已运行的服务。
UI 验收截图输出到 `artifacts/screenshots/`（成功态、重复转换态、取消恢复态），
机器可读汇总在 `artifacts/e2e-api-summary.json` 与 `artifacts/ui-e2e-summary.json`。

## 交互说明

- 「安全转换」：创建 Go 作业（默认 350ms 桩延迟，可用 `?delayMs=1800` 拉长以观察取消），
  轮询期间显示「取消转换」；成功后 Markdown 源码、预览、统计 chips、处置清单与
  一致性徽标在一次 `applyResult` 中同步更新。
- 「取消转换」：调用取消接口并停止轮询，把 HTML 输入恢复为本次转换开始前的快照、
  还原暂存选区，提示恢复结果；上一次成功的源码/预览保留不被覆盖。
- 「恢复转换前 HTML」：随时手动恢复最近一次转换快照（恢复控件在首次转换后常亮可用）。
- 「导出原因 JSON」：下载包含 `markdown/dropped/sanitizations/stats/fingerprint`
  的完整报告，被删除节点的原因可离线留存与审计。
