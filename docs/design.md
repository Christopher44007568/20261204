# 无障碍整改计划模块设计说明

## 1. 目标与范围

本模块用 Go（仅标准库）实现“无障碍整改计划流程”的本地可测试版本，覆盖：

- 新增整改计划，审查发现按**页面 + 严重程度**分组，支撑按阶段审查（critical → major → minor）。
- 每个计划项维护修复步骤、复核证据、复核记录与只追加历史。
- Go mock server 支持故障注入、失败重试与明确的 HTTP 状态码。
- 同一问题被多个计划引用时，计划项与完成条件彼此独立。
- 复核失败阻止计划关闭并恢复整改状态；删除证据让全部依赖项回到待复核但保留历史。
- 多入口并行处理时，旧响应转入历史，迟到响应不能覆盖已确认的完成状态。

## 2. 目录结构

```text
cmd/mockserver/              可启动的 mock server 入口
internal/remediation/        领域模型与内存服务（核心业务规则）
  types.go                   实体、状态枚举、分组函数
  service.go                 服务骨架、错误、存储与快照
  service_plan.go            计划创建、问题引用（独立计划项）
  service_workflow.go        修复步骤、证据提交
  service_review.go          复核、阶段审查、阶段推进、计划关闭
  service_evidence.go        证据软删除与跨计划级联
internal/httpapi/            mock server：路由、DTO、故障注入、错误映射
internal/client/             重试客户端、入口状态与迟到响应防护
docs/design.md               本文件
```

## 3. 状态模型

计划项（`PlanItem`，粒度为“计划 × 问题”）：

- `open` 待整改 → 提交证据后 `pending_review` 待复核
- 复核通过且满足该计划独立记录的完成条件 → `done`
- 复核失败 / 完成条件不满足 / 有效证据被删除 → 回到 `open` 或 `pending_review`

计划（`Plan`）：

- `open` 整改中；阶段复核期间置 `reviewing`；全部计划项 `done` 后可 `closed`
- 复核失败会把 `reviewing` 回退为 `open`
- 关闭时只要存在非 `done` 计划项即返回 `CLOSE_BLOCKED`，计划保持未关闭

## 4. 关键规则落点

### 4.1 分组与阶段审查

- `GroupFindings` 先按页面、再按严重程度（critical、major、minor）分组。
- 计划默认阶段为 `critical → major → minor`；`PhaseReview` 仅复核当前阶段的计划项，
  `AdvancePhase` 要求当前阶段全部完成才允许推进。

### 4.2 同一问题被多个计划引用

- `AttachFinding` 每次生成独立的 `PlanItem`（独立 ID、状态、步骤、证据、复核记录）。
- 完成条件 `Completion{RequiredSteps, RequiredEvidence}` 保存在各自计划项内，互不同步。
- 计划 A 的计划项复核通过不会改变计划 B；关闭计划 A 也不会处理计划 B。

### 4.3 复核失败阻止关闭

- `ReviewItem` 失败时记录复核意见、状态恢复 `open`，并返回 `ErrReviewFailed`。
- `ClosePlan` 发现任何非 `done` 项即返回 `ErrCloseBlocked`，同时写入 `close_blocked` 历史。
- HTTP 层分别映射为 `422 REVIEW_FAILED` 与 `409 CLOSE_BLOCKED`。

### 4.4 删除证据与历史保留

- 证据删除为软删除（设置 `DeletedAt`），记录本身保留。
- `RemoveEvidence` / `RemoveEvidenceByReference` 会把所有引用该证据的计划项
  （可分布在多个计划）置回 `pending_review`。
- 每个受影响计划都追加 `evidence_removed` 历史事件；此前的完成、复核历史不删除。

### 4.5 mock server 失败重试与明确状态

- `FaultPolicy` 可按“方法 + 路径前缀”注入 N 次瞬时失败，响应
  `503 TEMPORARILY_UNAVAILABLE`，并显式携带 `retryable: true`。
- 客户端对 503/502/504/408 与传输错误做指数退避重试（默认 3 次），
  4xx 等非重试错误立即返回，错误对象包含状态码、错误码、是否可重试与尝试次数。
- 领域错误统一映射：404 `NOT_FOUND`、409 `VERSION_CONFLICT/PLAN_CLOSED/CLOSE_BLOCKED`、
  422 `REVIEW_FAILED`、400 `VALIDATION_ERROR`。

### 4.6 并行入口与迟到响应

- `EntryStore` 为每个入口（不同页面/菜单视图）维护独立的当前状态与完整响应历史。
- 每个到达入口的响应先写入历史，再决定是否采用。
- 两道防护：
  1. 版本号回退（`version < current.version`）判定为 `stale_version`，不覆盖。
  2. 当前已是终端态 `done` / `closed` 时，任何迟到响应都被 `terminal_state_guard` 拒绝。
- 被拒绝的响应仍保留在历史中，标记 `applied=false` 与原因。

### 4.7 乐观并发

- 计划维护单调递增的 `Version`；写操作可携带 `expectedVersion`，
  不匹配时返回 `ErrConflict`（HTTP 409 `VERSION_CONFLICT`）。

## 5. HTTP API 摘要

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/v1/health` | 健康检查（可注入故障） |
| POST/GET | `/api/v1/findings` | 登记/列出审查发现 |
| GET | `/api/v1/findings/groups` | 按页面与严重程度分组 |
| POST/GET | `/api/v1/plans` | 创建/列出计划 |
| GET | `/api/v1/plans/{id}` | 计划详情（含版本、历史） |
| POST | `/api/v1/plans/{id}/items` | 引用问题，独立记录完成条件 |
| POST/PUT | `/api/v1/plans/{id}/items/{itemId}/steps[/{stepId}]` | 修复步骤 |
| POST | `/api/v1/plans/{id}/items/{itemId}/evidence` | 提交证据 → 待复核 |
| POST | `/api/v1/plans/{id}/items/{itemId}/reviews` | 单项复核 |
| POST | `/api/v1/plans/{id}/phase-review` | 当前阶段批量复核 |
| POST | `/api/v1/plans/{id}/advance` | 推进到下一阶段 |
| POST | `/api/v1/plans/{id}/close` | 关闭计划（复核失败则阻止） |
| DELETE | `/api/v1/evidence/{evidenceId}` | 软删除证据并级联待复核 |
| GET | `/api/v1/plans/{id}/history` | 只追加历史 |

## 6. 本地运行与测试

```bash
go test ./...          # 全部单元与集成测试
go test -race ./...    # 竞态检测
go run ./cmd/mockserver # 默认 :8080，可用 MOCK_SERVER_ADDR 覆盖
```

测试中通过 `FaultPolicy.InjectFailures(method, pathPrefix, count)` 注入故障，
通过 `EntryStore` 模拟不同入口的并行响应到达。
