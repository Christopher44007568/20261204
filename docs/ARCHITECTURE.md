# 多语言本地化签核模块

纯 Go 实现（仅标准库），按语言隔离本地化签核状态，支持独立审校步骤、术语检查、
源文案变更联动失效、失败重试与可重复验证、快照恢复（upsert）。

## 包结构

- `internal/l10n`：核心领域逻辑（线程安全的内存 `Store`）
  - `store.go` 状态存储、语言注册、按语言失效
  - `source.go` 源文案 upsert 与受影响键/语言报告
  - `translation.go` 单语言译文 upsert、术语检查
  - `glossary.go` 术语表版本化更新与差异重新定位
  - `signoff.go` 审校步骤、签核、回退、状态投影
  - `publish.go` 发布前就绪度（列出未重新签核语言）
  - `snapshot.go` 快照导出与按条件恢复（更新而非复制）
  - `retry.go` 指数退避重试，仅重试暂时性错误
  - `errors.go` 永久错误（400/409）与可重试错误（503）分类
- `internal/api`：HTTP 样例接口与带重试的 Go 客户端
- `cmd/demo`：端到端可运行示例

## 样例接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/api/sources` | upsert 单个源文案，返回受影响文本键与语言 |
| POST | `/api/sources/batch` | 批量源文案变更，聚合受影响报告 |
| GET | `/api/sources` | 列出源文案 |
| POST | `/api/languages/{lang}/steps` | 配置该语言独立审校步骤 |
| POST | `/api/translations/{lang}` | upsert 某语言译文（不影响其他语言） |
| PUT | `/api/glossaries/{lang}` | 更新术语表并重新定位差异 |
| GET | `/api/glossaries/{lang}/violations` | 当前术语差异 |
| POST | `/api/reviews/{lang}/{step}` | 审批单个审校步骤 |
| POST | `/api/signoffs/{lang}` | 签核（幂等，可重复验证；可注入 503 演示重试） |
| POST | `/api/signoffs/{lang}/rollback` | 回退单语言签核，保留其他语言结论 |
| GET | `/api/languages/{lang}/status` | 单语言状态投影 |
| GET | `/api/publish/readiness` | 发布前列出所有未重新签核语言 |
| GET | `/api/snapshot` | 导出快照 |
| POST | `/api/restore` | 按过滤条件恢复，已有对象更新而非复制 |

## 需求到实现的映射

1. 每种语言独立审校步骤与术语检查：`ConfigureSteps`、`checkTermsLocked`，
   状态按 `lang` 分桶。
2. 源文案变化使受影响语言签核失效：`UpsertSource` 仅对
   `referencingLanguagesLocked(key)` 调用 `invalidate(..., SOURCE_CHANGED)`。
3. 修改一种语言译文不影响其他语言：`UpsertTranslation` 只写目标语言分桶，
   且只失效该语言（`TRANSLATION_EDITS`）。
4. 源文案变化列出具体受影响文本键：返回 `SourceChangeReport.ChangedKeys`
   及每语言的键列表 `AffectedLanguages`。
5. 仅引用受影响键的语言失效、译文互不覆盖：失效以 `(lang,key)` 为粒度；
   译文按 `(lang,key)` upsert，原地更新不产生重复对象。
6. Go 样例接口失败重试、可重复验证：`Retry`/`RetryResult` 仅重试
   `TransientError`（HTTP 503）；签核端点幂等，重试安全。
7. 回退某语言保留其他语言结论：`Rollback` 只重置目标语言并记录
   `ROLLED_BACK`；术语表更新后 `UpdateGlossary` 重新运行术语检查定位差异。
8. 发布前列出未重新签核语言：`PublishReadiness.NotReSignedOff`，
   `CanPublish` 在全部语言就绪前阻断发布。
9. 过滤变化后恢复，遇到已有对象更新而非复制：`Restore(snap, RestoreFilter{...})`
   按 `Languages`/`Keys` 过滤，按主键 upsert，并在 `RestoreReport` 区分
   created/updated 计数。

## 运行

```bash
go test ./...          # 单元与接口测试（含重试、竞态检测用 -race）
go run ./cmd/demo      # 端到端演示
```
