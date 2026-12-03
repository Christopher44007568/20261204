# 博物馆借展申请数据服务 (Museum Loan Service)

Go 实现的借展申请数据服务。申请按 **请求版本** 返回结构化载荷，支持本地重试；
一个申请管理多件展品，并按 **藏品类别** 与 **运输方式** 推导材料和会签要求。

## 目录结构

| 路径 | 职责 |
| --- | --- |
| `loan/domain.go` | 领域模型：申请、展品、材料、会签、版本化载荷 |
| `loan/rules.go` | 规则表：按藏品类别、运输方式声明材料与会签 |
| `loan/plan.go` | 规则展开与重算；构建结构化载荷 |
| `loan/repository.go` | 仓储与 **版本校验的原子提交**，深拷贝隔离 |
| `loan/service.go` | 门面服务：创建、加/减展品、版本化读取、校验 |
| `loan/draft.go` | 运输方式新增的暂存草稿：提交/取消 |
| `loan/submit.go` | 多步骤提交管线、幂等、依赖失败包装 |
| `loan/recovery.go` | 可恢复队列：记录失败步骤，禁止伪造默认值 |
| `httpapi/` | HTTP handler 与带退避重试的 JSON 客户端 |
| `cmd/loanserver` | 可运行服务入口 |

## 规则模型

每件展品由 `类别 (CollectionCategory)` 与一组 `运输方式 (TransportMode)` 决定要求：

- 类别材料：如油画 `mat_painting_condition`、陶瓷 `mat_ceramic_fragility`。
- 运输材料：陆运 `mat_land_route`、空运 `mat_air_iat`、海运 `mat_sea_climate`、
  专人随身 `mat_courier_chain`。
- 类别会签：如油画/陶瓷都需 `sign_conservator`（馆长级文保员）。
- 运输会签：陆运/随身 `sign_registrar`，空运 `sign_air_freight` 等。

同一材料/会签代码若被多件展品需要，只存 **一条** 记录，`RequiredBy` 汇总所有来源，
载荷中以 `shared=true` 与 `exhibitIds` 暴露。

## 关键不变量与需求映射

1. **多展品管理**：`Exhibits` 为申请内的集合，新增/移除都触发 `recompute`。
2. **移除展品只删独占材料**：重算后仍有来源的材料保留（仅移除该来源），
   无任何展品需要的独占材料才删除；会签同样按存活展品整体重算。
3. **新增运输方式只补相关要求**：通过草稿 `StageTransportAddition` 暂存，
   只追加该方式派生的材料/会签；`CancelDraft` 丢弃暂存、恢复原申请，
   `CommitDraft` 单次原子提交。
4. **提交失败不产生版本分裂**：版本号挂在 **申请** 上而非展品上；仓储在私有工作副本上
   执行变更，失败则整笔回滚，展品不可能停留在不同版本。
5. **依赖失败进入可恢复队列**：提交管线分 `registry_check → risk_scoring →
   countersign_routing → submission_persistence` 四步；任一步依赖不可满足，
   用 `loan.DependencyFailure` 包装后将整笔操作入队，记录失败步骤与原因，
   绝不返回伪造的默认值。`RecoverTask` 从失败步骤续跑。
6. **快速切换目标不得恢复旧版**：所有写操作与版本化读取都带 `baseVersion`，
   与当前版本不符即返回 `ErrConflict`（HTTP 409）；恢复任务也校验基准版本，
   较新的未处理修改优先，旧版请求被拒绝而非覆盖。
7. **本地可重试**：客户端仅对网络错误与 `5xx/429` 做指数退避重试；
   `4xx`（含 409 版本冲突）立即返回。写操作配合 `Idempotency-Key`，
   服务端缓存结果（含排队中的恢复任务），重试不会重复执行或重复入队。

## HTTP 接口

所有写操作需带 `X-Base-Version` 头；可重试用 `Idempotency-Key` 头。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/applications` | 创建申请（含首批展品） |
| GET | `/applications/{id}` | 当前快照 |
| GET | `/applications/{id}/versions/{version}` | 按版本取结构化载荷 |
| POST | `/applications/{id}/exhibits` | 新增展品并重算 |
| DELETE | `/applications/{id}/exhibits/{exhibitId}` | 移除展品并重算 |
| POST | `/applications/{id}/draft/transports` | 暂存新增运输方式 |
| POST | `/applications/{id}/draft/commit` | 提交草稿（幂等） |
| DELETE | `/applications/{id}/draft` | 取消草稿，恢复原申请 |
| POST | `/applications/{id}/submit` | 提交；依赖失败返回 `202` 与恢复任务 |
| GET | `/applications/{id}/recovery` | 查看排队中的恢复任务 |
| POST | `/recovery/{taskId}/recover` | 恢复执行排队任务 |

依赖不可满足时 `submit`/`recover` 返回 `202 Accepted`，体含
`blocked=true` 与 `recoveryTask`（含 `failedStep`、`failureReason`）。

## 运行与测试

```bash
go test -race ./...           # 单元 + HTTP 端到端测试（含竞态检测）
go run ./cmd/loanserver       # 默认监听 :8080，LOAN_ADDR 可改地址
```

测试以可注入的 `Downstream` 模拟外部依赖故障，确定性地驱动
「失败入队 → 修复依赖 → 恢复提交」全过程。
