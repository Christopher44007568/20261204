# 20261204

Repository initialized for 20261204.

## 内容发布前检查流程（pubcheck）

一个零第三方依赖的 Go 服务加原生 JS 前端，覆盖发布前四类检查：

- 版权（`copyright`）：检查正文块是否带版权或许可依据，可人工确认并保留依据。
- 链接（`link`）：抽取 `http(s)` 链接并校验 scheme/host，定位到块内偏移。
- 敏感信息（`sensitive`）：邮箱、手机号、身份证号、密钥/口令等，可人工确认并保留依据。
- 版本说明（`release_note`）：校验 semver 版本、`YYYY-MM-DD` 日期和不少于 10 字的摘要。

每条检查都带 `location`（`blockId`/`blockKind`/`label`/`offset`/`length`）关联文档具体位置，并带确定性 `id`、`ruleVersion`、`contentFingerprint`、`checkedAt`，便于重复测试。

### 关键行为

- **定点失效**：块内容变化时，仅让 `location.blockId` 指向该块的检查变为 `invalidated`；其他位置的检查保持原状态。
- **依据保留**：版权与敏感信息检查失效时，已确认的 findings 写入 `retainedEvidence`，不会因内容变更丢失。
- **版本指纹**：块指纹与版本说明摘要共同计算文档 `fingerprint`；发布包记录的 `versionFingerprint` 必须等于最终内容指纹，内容变化后旧包自动转为 `stale`（不可发布）。
- **版本说明摘要**：修改版本/日期/摘要会重新计算 `releaseNote.digest` 与文档指纹，并使版本说明检查失效。
- **原子导出**：先写临时文件再 `fsync` + `rename`；导出前撤销并删除旧的可发布包，导出失败只留下 `failed`/`stale`/`revoked` 记录，不会留下可发布的旧包。
- **发布包字段**：记录最终 `versionFingerprint`、`releaseDigest`（导出文件 SHA-256）、`checkedAt`、`builtAt` 与检查快照。
- **批量处理**：`POST /api/batch` 对每条记录返回确定性 `recordId`；前端后台轮询刷新时通过调和逻辑保住选择草稿（`selected`/`draftOp`/`editorText`）和焦点（`focusRecordId`）。

### 约定响应字段

所有 Go 请求处理器输出统一信封：

```json
{
  "ok": true,
  "requestId": "req-0001",
  "timestamp": "2026-12-04T00:00:00Z",
  "data": { }
}
```

失败时 `ok=false` 并带 `error.code` 与 `error.message`。

### 主要接口

- `POST /api/documents`、`GET /api/documents/{id}`、`GET /api/documents`
- `POST /api/documents/{id}/blocks/{blockId}`：修改块内容并触发定点失效
- `PUT /api/documents/{id}/release-note`：修改版本说明并重算摘要
- `POST /api/documents/{id}/checks/{checkType}`：运行某类检查
- `POST /api/documents/{id}/checks/{checkId}/confirm`：确认版权/敏感依据
- `POST /api/documents/{id}/packages`：构建发布包（要求所有检查通过且指纹最新）
- `POST /api/documents/{id}/packages/{packageId}/export`：原子导出，`{"forceFail":true}` 可模拟失败
- `POST /api/batch`：批量处理多条操作记录

### 运行与测试

```bash
go test ./...
node --test web/app/reconcile.test.js

go run ./cmd/pubcheck
# 浏览器打开 http://localhost:8080
# 可用 PUBCHECK_ADDR、PUBCHECK_EXPORT_DIR 覆盖监听地址与导出目录
```

### 目录结构

- `internal/domain`：领域模型与 SHA-256 指纹/确定性 ID
- `internal/checker`：四类检查规则引擎
- `internal/store`：状态、定点失效、发布包构建与原子导出、批量处理
- `internal/exporter`：临时文件 + rename 的原子文件导出器
- `internal/httpapi`：统一信封的 HTTP 处理器
- `web`：原生 JS 前端，含可在 Node 中测试的批量视图调和逻辑
