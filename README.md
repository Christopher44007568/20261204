# 竞品调研证据收集（competitorresearch）

Go 标准库实现的竞品调研证据收集服务。观察、来源、时间与结论分别存储；
结论只引用证据，证据变化通过业务规则回退到待复核，导出时保留采集时的完整来源链。

## 运行与测试

```bash
go run ./cmd/server              # 默认 :8080，可用 EVIDENCE_ADDR 覆盖
go test ./...
go test -race ./...
go vet ./...

# 等价快捷命令
make run
make test
make race
make vet
```

## 领域模型

- `Study`：竞品调研项目，`businessKey` 是稳定业务编号。
- `Source`：来源对象，保存标题、定位、版本、元数据与采集时间。删除采用软删除，
  记录仍可按 ID 或业务编号读取。
- `Evidence`：只保存观察文本、来源集合、观察时间、采集时间与新鲜度
  （`fresh` / `aging` / `stale` / `unknown`）。`sources` 是采集时来源快照，
  后续来源版本变化不会篡改旧来源链。
- `Conclusion`：只保存结论文本与 `evidenceIds`。新增或合并证据不会自动确认结论。
- `HistoryEvent`：只追加审计记录，保留删除、合并、新鲜度变化和人工确认轨迹。

## 关键规则

- **证据去重**：相同研究、观察文本与观察时间生成相同指纹。重复采集不会新建证据；
  来源集合会做并集，结论中的证据引用按 ID 去重。
- **共享证据删除**：证据软删除后，所有引用它的结论统一回退
  `pending_review`，响应中列出 `affectedConclusionIds` 与完整结论摘要。
- **新鲜度变化**：证据新鲜度实际变化时，仅依赖该证据的结论进入待复核。
- **来源对象删除**：来源仍保留版本与元数据快照；依赖结论回退待复核。
  后续证据采集失败时，`CollectionFailure` 固化输入来源、来源版本与元数据，
  可继续按业务编号或失败 ID 定位。
- **显式确认**：只能通过确认接口把结论置为 `confirmed`；至少需要一项未删除证据。
- **报告来源链**：每个报告结论都带 `sourceChain`，逐项记录证据、来源业务编号、
  版本、定位与删除状态。

## HTTP API

所有请求和响应均为 JSON。错误返回：

```json
{"error":{"code":"VALIDATION_ERROR","message":"..."}}
```

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/healthz` | 健康检查 |
| `POST` | `/api/studies` | 创建调研项目 |
| `GET` | `/api/studies` | 项目列表 |
| `GET` | `/api/studies/{idOrBusinessKey}` | 项目详情 |
| `POST` | `/api/studies/{id}/sources` | 登记来源 |
| `GET` | `/api/sources/{idOrBusinessKey}` | 读取来源（删除后仍可读） |
| `DELETE` | `/api/sources/{id}` | 软删除来源并列出受影响结论 |
| `POST` | `/api/studies/{id}/evidence` | 采集证据并合并重复来源 |
| `GET` | `/api/studies/{id}/evidence` | 证据列表 |
| `PATCH` | `/api/evidence/{id}/freshness` | 修改新鲜度并级联待复核 |
| `DELETE` | `/api/evidence/{id}` | 删除共享证据并列出全部受影响结论 |
| `POST` | `/api/studies/{id}/conclusions` | 创建待复核结论 |
| `POST` | `/api/conclusions/{id}/evidence` | 追加证据引用（幂等、不自动确认） |
| `POST` | `/api/conclusions/{id}/confirm` | 人工显式确认结论 |
| `GET` | `/api/studies/{id}/report` | 导出报告与每条结论的来源链 |
| `GET` | `/api/studies/{id}/history` | 只追加历史 |
| `POST` | `/api/samples` | 按业务编号登记响应样例 |
| `GET` | `/api/samples/{businessKey}` | 按业务编号定位样例 |
| `GET` | `/api/failures?businessKey=...` | 查询采集失败及其输入来源/版本 |
| `POST` | `/api/batch` | 批量处理多条响应记录 |
| `GET` | `/api/batch/{businessKey}` | 查看当前结果与留档记录 |

## 批量优先级

`POST /api/batch` 按业务编号维护互不干扰的状态：

1. `expired` 或 `stale` 为真时只进入 `archived`，返回 `archived_expired`。
2. 最终确认（`final: true`）优先于普通响应；会取代同批次的较早普通结果。
3. 某业务编号一旦最终确认，后续响应（包括后续批次）只能留档，
   返回 `archived_after_confirmation`，不能改写当前确认结果。

响应中的 `records` 给出每条输入的 `applied`、`confirmed` 与处理原因，
`states` 给出每个业务编号当前采用的记录和完整留档集合。
