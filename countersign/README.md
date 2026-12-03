# 审查会签意见汇总

多位本地审查人分别对审查项记录意见与结论，汇总页实时归类为
**分歧 / 待补充 / 已解决 / 未通过 / 待处理**。任一意见更新后汇总立即重算；
撤回同意会保留全部历史，但不再维持通过状态。

## 技术栈与目录

- Go 标准库 `net/http` 后端，无第三方依赖；前端为原生 HTML/CSS/JS，无构建步骤。
- 前端通过 `go:embed` 内嵌进二进制，单文件即可运行。

```text
countersign/
├── cmd/server/            # 入口与演示种子数据
├── internal/domain/       # 领域模型与汇总计算纯函数（含单测）
├── internal/store/        # 并发安全内存存储 + JSON 持久化 + 幂等记录
├── internal/server/       # HTTP 路由、模式中间件、幂等中间件、内嵌前端
│   └── web_assets/        # index.html / style.css / api.js / app.js
└── data/                  # 运行期持久化文件（git 忽略）
```

## 本地运行

```bash
cd countersign
go run ./cmd/server -addr :8080 -data data/countersign.json
# 浏览器打开 http://localhost:8080
```

首次启动自动写入 5 条演示审查项，覆盖已解决、分歧、待补充、撤回后待处理、
已关闭只读五类场景。删除 `data/countersign.json` 可重新播种。

## 本地测试：离线 / 超时 / 成功

页面右上角“接口链路”下拉框（或 `PUT /api/mode`）可随时切换：

- `success`：正常处理。
- `offline`：除模式控制接口外，所有业务接口返回 `503`，前端提示并可重试。
- `timeout`：服务端挂起请求 5 秒；前端 2.5 秒先超时中断，可在切回成功后重试。

模式控制接口本身不受影响，保证测试时永远能切回成功链路。

## 需求实现对照

| 需求 | 实现方式 |
| --- | --- |
| 多位审查人分别记录意见和结论 | `PUT /api/items/{id}/opinions/{reviewer}`，按审查人独立追加版本 |
| 汇总页显示分歧、待补充、已解决项 | `domain.ComputeAll` 分组，前端汇总卡片与列表徽章实时展示 |
| 任一意见更新后汇总同步变化 | 每次写操作都重算并随响应返回新 `summary`，前端刷新全局汇总 |
| 撤回同意保留历史但不能维持通过 | 撤回仅置 `withdrawn` 标记，版本不删；通过要求所有审查人有效同意，撤回即回到待处理 |
| 离线 / 超时 / 成功可本地重试 | 模式中间件 + 前端超时中断与重试按钮，重试沿用同一幂等键 |
| 冲突意见并列展示 | `summary.conflicts` 两两配对，详情页冲突区并列呈现 |
| 补充说明只影响目标条目 | 补充说明挂在具体 `Item` 上，其它条目数据不变 |
| 关闭会签不能删除原始意见 | 关闭后写接口返回 `409 item_closed`，意见与历史完整保留、只读展示 |
| 快速切换目标，历史仅查看、当前操作可继续 | 详情请求带“世代号”，过期响应不渲染；各审查项操作独立，不打断其它目标 |
| 回到前台重复投递只保留一份结果 | 写请求带 `Idempotency-Key`，服务端缓存首次响应并以 `Idempotent-Replayed: true` 重放 |

## 幂等与去重

- 所有写请求可携带 `Idempotency-Key`（前端自动生成 UUID）。
- 服务端仅缓存 2xx 响应；同键重复投递直接返回首次结果，不产生第二份副作用。
- 前端对同一键的在途请求合并为一个网络请求，快速连点或回到前台自动重试都不会重复投递。
- 幂等记录随数据文件持久化，进程重启后重复投递仍然只生效一次。

## 主要接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/summary` | 全量汇总分组与通过数 |
| GET | `/api/items` | 审查项列表 + 汇总 + 审查人 |
| GET | `/api/items/{id}` | 单项详情与单项汇总 |
| POST | `/api/items` | 新建审查项 |
| PUT | `/api/items/{id}/opinions/{reviewer}` | 提交/更新意见（追加历史版本） |
| POST | `/api/items/{id}/opinions/{reviewer}/withdraw` | 撤回当前意见 |
| POST | `/api/items/{id}/supplements` | 追加仅作用于该条目的补充说明 |
| PUT | `/api/items/{id}/closed` | 关闭/重开会签（关闭后只读） |
| GET | `/api/items/{id}/history` | 只读历史：意见版本 + 条目事件 |
| GET/PUT | `/api/mode` | 读取/切换 success、offline、timeout |

## 测试

```bash
go test ./...
```

- `internal/domain`：通过、撤回、冲突配对、待补充、一致驳回、分组计数。
- `internal/server`：幂等重放、离线 503、超时挂起与恢复、关闭只读、撤回失效、
  补充说明隔离。
