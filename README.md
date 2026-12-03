# 出版物投稿受理工作流（pubintake）

按文章类型要求不同附件与声明的投稿受理工作台：检查缺项、生成补充材料请求清单、
逐项即时更新可提交状态；切换类型时已传附件进入待处理区（二次确认才清理）；
补充材料后只重开依赖新附件的声明并保留全部版本；关闭重进时过期回调只丢弃或留痕；
源对象删除后出版物环节展示的仍是已保存结果。Go 请求处理器按请求隔离并发输出，
配套 Playwright 页面验收与并发页面比较脚本。

## 一键验收

```bash
bash scripts/run-checks.sh
```

该脚本依次执行：`gofmt`、`go vet`、`go test ./...`、`npm test`
（14 个 Node 状态机测试）、构建、启动两个临时服务、`page-compare` 并发比较、
`e2e-api`（22 项 API 断言）、`ui-e2e`（34 项 Playwright 浏览器断言；截图输出到
`artifacts/screenshots/`，并发逐请求输出到 `artifacts/compare/`）。
竞态安全已用 `go test -race ./...` 单独验证通过。

也可以分别运行：

```bash
go test ./...                 # Go 规则/存储/HTTP/并发隔离测试
go test -race ./...           # 竞态检测（已通过）
npm test                      # Node 纯状态机测试
bash scripts/run-api-e2e.sh   # 自建临时服务跑 API E2E

# 手动启动服务
PORT=18035 DATA_DIR=./data go run .
# 打开 http://127.0.0.1:18035/ （默认种子受理单 PUB-2026-0035）
BASE_URL=http://127.0.0.1:18035 node scripts/e2e-api.mjs
BASE_URL=http://127.0.0.1:18035 node scripts/page-compare.mjs
BASE_URL=http://127.0.0.1:18036 node scripts/ui-e2e.mjs   # 需另起一个全新种子服务
```

环境变量：`PORT`（默认 `8080`）、`HOST`（默认 `127.0.0.1`）、`DATA_DIR`
（默认 `./data`，含 `pubintake.json` 与 `blobs/`）。仅使用 Go 标准库；前端为
原生 ES Module，无构建步骤。UI E2E 优先使用 `playwright-core`，找不到时回退到
本机 `/home/hj/tmp-diff-e2e/node_modules/playwright-core` 与 Chromium 1255。

## 需求与实现对照

- 按文章类型要求不同附件/声明、检查缺项并生成补充材料请求清单：
  `internal/pub/catalog.go`（5 种类型、9 类槽位、声明依赖边）、`Evaluate` 与
  `ApplyGenerateRequestList`；页面“补充材料请求清单”面板与 `data-testid="request-item-*"`。
- 补充一项后清单与可提交状态即时更新：每次上传/确认的响应都返回完整 `checklist`；
  前端 `web/js/app.js` 渲染服务端快照；纯规则镜像在 `web/js/workflow.js` 并由
  `test/workflow.test.js` 覆盖（“补充一项后计数 4→3…”）。
- 已上传附件不因字段隐藏被静默丢弃：上传校验槽位必须属于当前类型（`SLOT_NOT_APPLICABLE`）；
  切换类型把不适用槽位的全部版本整体移入 `pending` 待处理区；`Consistency`
  会检出“活动表存在隐藏槽位但未隔离”。
- 补充材料后只重开依赖缺失附件的声明、已上传内容保留版本：
  `ApplySubmitSupplements` 仅把“依赖槽位最新版本 seq 晚于声明确认 seq”的已确认声明
  置为 `reopened`，其余保持；上传一律 append 新版本（`AttachmentVersion`），
  旧版本与 blob 均保留，可经下载端点取指定版本。
- 类型变化导致附件不可用 → 待处理区 → 用户确认后才能清理：
  `POST /api/cases/{id}/pending/{pid}/cleanup` 不带 `confirm` 只发起请求；
  直接 `confirm:true` 但未经过请求步返回 `409 CONFIRMATION_REQUIRED`；两步完成后
  才删除条目与 blob，并写 `pending.cleaned` 审计事件；也可 `restore` 切回匹配类型恢复。
- 提交成功前清单与最终材料集合一致：清单行、`BuildManifest`、提交校验共用同一
  `Evaluate`/schema；每个 View 带 `consistency` 报告；提交时再次校验，失败返回
  `409 CHECKLIST_INCOMPLETE` + 清单；成功后 `submission.manifest` 的槽位顺序与
  清单中已满足附件行严格一致（Go/JS/API/UI 四层断言）。
- 关闭并重进环节，过期回调只能丢弃或留痕：前端 `createStageSession` epoch 令牌 +
  `guardCallback`，过期回调不触碰状态并写入留痕面板（`data-testid="trace-stale"`）；
  页面内置“模拟过期回调（1.5 秒）”可复现。服务端对 `base_rev` 过期的写请求返回
  `409 STALE_REVISION`、响应头 `X-Stale-Callback: discarded-logged`，并写入
  案例 `stale_log`（`RecordStale`，不推进修订号）。
- 源对象删除后看到的就是保存结果：案例创建时快照源对象；`DELETE /api/sources/{id}`
  标记源删除并同步关联案例 `source_deleted`，案例数据/附件/声明/提交结果不动；
  页面显示 `data-testid="source-deleted-banner"`，刷新/重进后由持久化 JSON 复原
  （UI E2E 含 reload 断言，Go 测试含重新打开存储断言）。
- Go 请求处理器按请求隔离并发输出供页面比较：中间件为每个请求生成/透传
  `X-Request-Id` 与独立 `reqLog` 缓冲，结束时写入带互斥的请求记录环；
  `GET /api/debug/requests` 与 `/api/debug/requests/{id}` 可查每请求隔离日志；
  所有响应快照为深拷贝，`go test -race` 与 24 并发 `page-compare` 验证无竞争、
  HTML 逐字节一致、归一化 JSON 一致、每请求日志独立。

## 目录结构

```
main.go                     # 入口：embed web/，启动 HTTP 服务
internal/pub/
  catalog.go                # 文章类型/附件槽位/声明依赖配置
  model.go                  # Case/版本/待处理项/声明/轮次/提交/事件模型
  engine.go                 # Evaluate 清单、Consistency、Manifest、序号与错误
  actions.go                # 类型切换/上传/确认/补充轮次/待处理/提交等状态迁移
  store.go                  # JSON 持久化、blob、请求记录环、深拷贝快照
  seed.go                   # 确定性演示种子 PUB-2026-0035/0036
  server.go / handlers.go   # 路由、请求日志中间件、JSON+multipart API、下载
  *_test.go                 # 规则测试 + HTTP/并发/源删除/持久化测试
web/
  index.html  styles.css
  js/catalog.js             # 与 Go 同构的前端配置
  js/workflow.js            # 纯状态机 + epoch 会话守卫（Node 可测）
  js/api.js                 # fetch 客户端（X-Request-Id、ApiError）
  js/render.js              # 模板渲染与全部 data-testid
  js/app.js                 # 控制器、事件委托、环节关闭/重入、过期回调模拟
test/workflow.test.js       # node:test 14 项
scripts/                    # run-checks.sh / run-api-e2e.sh / e2e-api.mjs / ui-e2e.mjs / page-compare.mjs
artifacts/screenshots/      # UI 验收截图（01..07）
artifacts/compare/          # 并发逐请求页面/JSON 输出与 summary.json
```

## HTTP API（均为 JSON，除上传/下载）

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` `/api/catalog` | 健康检查 / 类型与规则目录 |
| GET | `/api/sources` · DELETE `/api/sources/{id}` | 源对象列表 / 删除源对象 |
| GET | `/api/cases` · POST `/api/cases` | 受理单列表 / 新建（可带 `source_id`） |
| GET | `/api/cases/{id}` | 案例 + `checklist` + `consistency` |
| POST | `/api/cases/{id}/type` | `{article_type}`（空串清空），隔离不可用附件 |
| POST | `/api/cases/{id}/attachments` | multipart `file` 或 JSON `{slot_id,file_name,content_base64}`，追加版本 |
| GET | `/api/cases/{id}/attachments/{slot}/download?v=n` | 下载当前/指定版本 |
| POST | `/api/cases/{id}/declarations/{decl}/confirm` | 确认声明 |
| POST | `/api/cases/{id}/supplement` | 提交补充材料轮次，按需重开声明 |
| POST | `/api/cases/{id}/request-list` | 生成编号补充材料请求清单 |
| POST | `/api/cases/{id}/pending/{pid}/cleanup` | `{confirm:false}` 请求确认 / `true` 清理 |
| POST | `/api/cases/{id}/pending/{pid}/restore` | 恢复待处理附件 |
| POST | `/api/cases/{id}/submit` | 校验清单与一致性后提交 |
| GET | `/api/debug/requests[/{id}]` | 每请求隔离日志记录（页面比较/排障） |

所有写接口接受 `base_rev` 做乐观并发；过期返回 409 `STALE_REVISION`。

## 页面 testid 约定（供外部页面比较/自动化）

关键钩子：`publication-stage`、`stage-closed`、`reenter-stage`、`stage-epoch`、
`case-id`、`case-select`、`article-type-select`、`source-deleted-banner`、
`dev-delete-source`、`missing-attachment-count`、`open-decl-count`、
`missing-count`、`submittable-flag`（`data-state=ready|blocked`）、`submit-btn`、
`slot-row-<slot>`、`slot-status-<slot>`、`upload-input-<slot>`、`upload-btn-<slot>`、
`version-list-<slot>`、`decl-row-<decl>`（`data-state`）、`decl-state-<decl>`、
`decl-confirm-<decl>`、`generate-request-btn`、`submit-supplement-btn`、`last-round`、
`request-item-<id>`、`pending-panel`、`pending-item-<pid>`、`pending-cleanup-<pid>`、
`pending-cleanup-confirm-<pid>`、`pending-restore-<pid>`、`pending-empty`、
`submission-success`、`submission-id`、`manifest-list`、`trace-panel`、`trace-stale`、
`dev-stale-callback`、`event-entry`、`toast`。

## 演示数据

- `PUB-2026-0035`（研究论文，源 `SRC-2026-0035`）：已有稿件正文、投稿信 v1；
  伦理/利益冲突声明已提前确认（其依赖附件尚缺），作者贡献与数据声明待确认——
  正好演示“上传缺项 → 提交补充 → 仅重开伦理/利益冲突声明 → 重确认 → 切综述
  隔离伦理批件 → 二次确认清理 → 提交”的完整链路。
- `PUB-2026-0036`（读者来信）：空材料草稿，用于并发与其他类型场景。

持久化文件 `data/pubintake.json`（原子替换写入），附件字节在 `data/blobs/`；
删除该文件重启即恢复种子。
