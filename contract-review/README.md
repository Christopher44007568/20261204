# 合同受理审查流程系统

Go 标准库实现的合同受理审查工作流（无第三方依赖），含可切换的边界数据场景接口、
规则引擎、版本化受理与只读归档，前端为原生 HTML/JS 单页（通过 `embed` 托管）。

## 运行

```bash
cd contract-review
go run ./cmd/server -addr :8080 -data data/contract-review.json
# 浏览器打开 http://localhost:8080
```

数据以 JSON 落盘，进程重启后自动恢复；不指定 `-data` 则仅使用内存存储。

## 规则模型

审查路径由三个要素动态决定（`internal/rules/engine.go`）：

| 维度 | 取值 | 影响 |
| --- | --- | --- |
| 合同类型 | 采购 / 销售 / 服务 / 不动产 | 不动产额外要求权属证明；采购中额以上要求比价材料 |
| 金额 | ≤10万 / 10万<金额≤100万 / >100万（严格大于） | 越过 10 万触发财务审查；越过 100 万触发法务、风控、管理审批及决议/意见书 |
| 对方主体 | 企业 / 政府机关 / 自然人 / 境外 | 政府触发审批备案且中额即启用法务；自然人要身份证明；境外触发公证认证与风控 |

每项材料声明 `dependsSteps`（缺失时影响的审查步骤），是“补件只重开依赖项”的数据基础。

## 业务要求与实现对照

1. **按类型/金额/主体区分材料与步骤**：规则引擎 `rules.Evaluate` 输出材料清单与启用步骤，前端“预览规则路径”可查。
2. **支持补件、退回、重新进入**：`/supplement`、`/return`、`/reenter`；退回保留全部材料与结论，重入沿用同一任务身份。
3. **Go 样例接口生成边界数据、可切换场景**：`GET /api/scenarios` 提供 8 个场景（10 万临界、100 万临界、缺件、政府/自然人/境外、不动产、主体变更重受理），`POST /api/scenarios/{key}/play` 一键演练完整脚本。
4. **补件只重开依赖缺失材料的审查，其他结论保留**：`service.reopenDependentSteps` 仅把挂起/驳回且依赖新补材料的步骤置为 `reopened`，已通过步骤不动（见测试 `TestSupplementReopensOnlyDependentSteps`）。
5. **终止后只读可查，重新受理必须新版本**：终止/通过置 `readOnly=true`，所有写接口返回 409；`/reaccept` 强制 `version+1` 并生成新任务 ID，旧版本保留在归档中。
6. **金额或主体变化导致路径变化时旧人工结论重新确认**：重新受理比较路径键，路径变化时把旧版已通过的人工步骤标记 `pathChanged` 并重置为待审查（见 `TestPathChangeForcesReconfirm`）。
7. **取消后暂存记录带任务身份、可续作**：`/cancel` 记录原状态与任务 ID，`/resume` 恢复取消前状态，身份不变（`TestCancelKeepsIdentityAndResume`）。
8. **重复同类动作历史仅作查看、当前操作可继续**：重复启动/提交/退回/取消/终止以 `duplicate=true` 只追加历史，不改变状态、不加锁（`TestDuplicateActionsRecordOnly`）。

## 任务状态机

```
draft ──start──▶ in_review ──全部步骤通过──▶ approved（只读）
                   │  ▲            │
          supplement│  │resume     ├──terminate──▶ terminated（只读）
                   ▼  │            ├──return──▶ returned ──reenter──▶ in_review
              supplementing        └──cancel──▶ cancelled ──resume──▶ 原状态
```

## HTTP 接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/scenarios` | 边界场景列表 |
| GET | `/api/scenarios/{key}` | 预览场景规则路径（材料+步骤） |
| POST | `/api/scenarios/{key}/play` | 按场景生成数据并执行演示脚本 |
| POST | `/api/contracts` | 新建合同与首个受理版本（暂存） |
| GET | `/api/contracts` / `/{id}` | 合同聚合（含全部版本） |
| POST | `/api/contracts/{id}/reaccept` | 重新受理，建立新版本 |
| GET | `/api/tasks/{id}` | 任务详情（材料/步骤/历史） |
| POST | `/api/tasks/{id}/start` | 启动审查（重复调用仅记历史） |
| POST | `/api/tasks/{id}/materials` | 提交/补材料，自动最小重开 |
| POST | `/api/tasks/{id}/review` | 单步人工结论 pass/suspend/reject |
| POST | `/api/tasks/{id}/supplement` | 发起补件 |
| POST | `/api/tasks/{id}/supplement/resume` | 补件完成恢复审查 |
| POST | `/api/tasks/{id}/return` `/reenter` | 退回 / 重新进入 |
| POST | `/api/tasks/{id}/cancel` `/resume` | 取消暂存 / 续作 |
| POST | `/api/tasks/{id}/terminate` | 终止转只读 |

请求头 `X-Actor` 可指定操作人；错误码：400 参数、404 不存在、409 状态冲突/只读。

## 测试

```bash
go test ./... -count=1
```

覆盖金额严格大于边界、主体驱动路径、补件最小重开、取消续作身份不变、终止只读 409、
重新受理新版本与路径变化重新确认、重复动作幂等、HTTP 集成与 JSON 持久化恢复。

## 目录结构

```
cmd/server          入口与 embed 托管
internal/domain     领域模型与状态常量
internal/rules      规则引擎（类型/金额/主体 → 材料/步骤）
internal/scenarios  8 个可切换边界场景与演示脚本
internal/store      内存存储 + JSON 落盘（互斥串行化）
internal/service    工作流动作与状态机
internal/api        HTTP 路由与错误映射
cmd/server/web      前端单页（index.html / styles.css / app.js）
```
