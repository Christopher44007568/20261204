# 20261204

Repository initialized for 20261204.

## 监管检查整改跟踪（recttrack）

把监管检查发现拆分为整改任务，逐项关联责任人、期限与证据；活动关闭依赖
全部整改项复核通过且复核证据齐备。

### 模块结构

- `domain/`：领域模型与状态枚举（检查、发现、活动、任务、证据、历史）。
- `tracker/`：整改跟踪核心服务，互斥锁保护，支持注入时钟，覆盖全部状态流转规则。
- `api/`：接口契约 `Client`、泛型列表封装 `ListResponse[T]` 与空结果样例 `EmptyListSample`。
- `simulator/`：Go 接口模拟器，按 `sessionID` 隔离数据，并发安全；无数据时返回空结果样例。
- `view/`：双视图同步层，按稳定主键 upsert，已存在对象只更新不复制。

### 关键规则

- 活动关闭：所有整改任务为 `passed` 且存在有效复核证据，否则返回 `ErrActivityNotReady`。
- 任务重新打开：活动状态回退到 `pending_review`（待复核），其他已通过任务保持通过。
- 证据过期：`SweepExpiredEvidence` 只把引用该证据的任务退回 `awaiting_evidence`
  （待补证），不引用它的任务和活动不受影响；重新补证后提交即重新校验。
- 删除任务：先从活动任务列表与历史记录中解除引用，再清理独占证据，杜绝悬空引用。
- 视图同步：同 ID 对象执行更新而不是复制；空结果样例不物化任何对象。
- 并发隔离：`Tracker` 与 `Simulator` 均通过 `sync.Mutex` 串行化写操作，
  模拟器按会话维护独立数据空间，`go test -race` 验证无数据竞争。

### 运行

```bash
go test -race ./...
go vet ./...
```
