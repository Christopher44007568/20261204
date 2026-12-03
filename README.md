# 基金资格筛查服务（fundscreen）

Go 实现的基金资格筛查流程，按申请人类型、地区、项目阶段和单位条件判断资格，
支持增量重算、人工例外全生命周期、可回放的请求代理，以及筛查结论的只读保护。

## 运行

```bash
go run ./cmd/fundscreen \
  -upstream-addr 127.0.0.1:8081 \
  -proxy-addr 127.0.0.1:8080 \
  -replay-dir data/replay
```

- 业务 API 与结果页：`http://127.0.0.1:8081`，结果页路径 `/ui/applications/{id}`
- 记录代理入口：`http://127.0.0.1:8080`，所有经过代理的请求都会记录来源并落盘到 `data/replay/replay.jsonl`

## 需求与实现对照

| 需求 | 实现位置 |
| --- | --- |
| 按申请人类型/地区/阶段/单位条件判断 | `internal/screening/rules.go` 九条规则（R001-R009） |
| 结果页展示每条规则与最终决定路径 | `internal/webapi/web/index.html`、`app.js`；路径数据见 `screening.DecisionPath` |
| 多规则同时失败全部列出 | 引擎无短路，`DecisionPath.FailedRules` 汇总全部失败规则 |
| 修改单字段只重算依赖规则，其余结果复用 | 规则声明 `DependsOn()`；依赖哈希 + 缓存见 `engine.go`、`digest.go` |
| 不受影响的人工例外保持有效 | 例外按规则挂载，字段补丁不触碰无关例外（`service.go` 补丁/评估链路） |
| 例外记录审批来源和有效期 | `ManualException.ApprovalSource/ReferenceNo/ExpiresAt`，缺失来源或过期时间拒绝写入 |
| 规则更新后旧例外重新核验 | `Service.UpdateRules` 将版本失配例外置为 `needs_rereview`，重审批后绑定新版本 |
| 切换地区不删除已上传材料 | 材料独立于地区字段存储，地区 PATCH 不触及材料（`Store.PutMaterial`/`UpdateFields`） |
| Go 请求代理记录来源、可回放 | `internal/recproxy`，记录 IP/UA/Referer/请求头/体哈希，JSONL 落盘并支持回放 |
| 重复筛查：旧结果转只读，后到结果不改写已确认结论 | 新运行把旧草稿置 `superseded_readonly`；确认后的运行哈希与状态锁定（`Store.MarkSuperseded/ConfirmRun`） |

## 主要 API

- `POST /api/applications` 创建申请单
- `PATCH /api/applications/{id}/fields` 单/多字段修改，响应附带重算与复用规则清单
- `POST /api/applications/{id}/materials` 上传材料（multipart：`type`、`file`）
- `POST /api/applications/{id}/exceptions` 登记人工例外（必须含 `approval_source`、`expires_at`）
- `POST /api/applications/{id}/exceptions/{excID}/reapprove` 规则更新后重新核验
- `POST /api/applications/{id}/screenings` 创建一次筛查运行；`POST /api/screenings/{runID}/confirm` 确认锁定
- `PUT /api/rules` 整集替换规则并触发旧例外复核
- `GET /api/proxy/records`、`POST /api/proxy/records/{id}/replay` 代理记录与回放

## 测试

```bash
go test ./... -race -count=1
```

覆盖：多规则失败汇总、增量重算与例外存活、例外过期、规则更新复核、
材料跨地区保留、运行只读与确认锁定、代理来源记录与回放（含 JSONL 落盘）。
