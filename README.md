# 20261204

Repository initialized for 20261204.

## 出版更正申请流程

一个零外部依赖的全栈示例：Go 标准库提供请求处理器与边界受控数据，原生
HTML/CSS/JS 页面负责操作与比对。

### 业务规则

- 申请时选择受影响的版本、段落和一个或多个渠道，并记录错误类型、更正文本、传播计划。
- 同一段落出现两个待发布更正时自动登记冲突；未显式合并前，生成发布包返回 409。
- 冲突必须显式合并：选定保留记录与合并文本，其余记录标记为 `merged` 只读历史。
- 发布包按渠道生成独立清单，同一更正出现在其勾选的每个渠道包中。
- 撤回一条更正只改变自身状态，不删除、不影响同段落其他更正。
- 已发布记录只读；需要修改时基于原记录追加一条全新更正，历史不被覆盖。
- 取消编辑会把表单恢复为打开时的原始选择；新建表单恢复到最近基线。
- 检查点快照完整状态；暂存内容始终携带 `ownerType/ownerId`，回滚后按所属对象还原。
- 两个写入入口（请求头 `X-Entry-Point: entry-a|entry-b`）并发写入时由互斥锁串行化，
  旧记录保持只读、操作不中断，操作日志保留入口来源与连续序号。
- `/api/boundary-data` 提供固定边界用例，页面可逐条调用接口比较期望状态码。

### 目录结构

- `cmd/server`：HTTP 处理器、静态文件服务、边界数据端点。
- `internal/correction`：领域模型、内存存储、业务规则与单元测试。
- `web`：页面（`index.html`、`styles.css`、`app*.js`）。

### 运行

```bash
go run ./cmd/server
# 自定义端口与页面目录
ADDR=:19001 WEB_DIR=web go run ./cmd/server
```

打开 `http://localhost:8080`（或自定义端口）。

### 测试

```bash
go test ./... -count=1 -race
go vet ./...
gofmt -w .
```

### 主要接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/reference` | 版本、段落、渠道基础数据 |
| GET | `/api/boundary-data` | 边界受控用例与长度上限 |
| POST | `/api/corrections` | 创建更正申请 |
| PUT | `/api/corrections/{id}` | 修订待发布更正 |
| POST | `/api/corrections/{id}/withdraw` | 撤回（不影响其他更正） |
| POST | `/api/corrections/{id}/follow-up` | 对已发布记录追加新更正 |
| GET | `/api/conflicts` | 冲突列表（含已解决历史） |
| POST | `/api/conflicts/merge` | 显式合并冲突 |
| POST | `/api/releases/generate` | 按渠道生成独立发布包 |
| GET | `/api/releases` | 发布包清单 |
| PUT | `/api/drafts` | 暂存表单（必须带所属对象） |
| GET | `/api/drafts` | 暂存列表 |
| POST | `/api/checkpoints` | 创建历史检查点 |
| POST | `/api/checkpoints/{id}/rollback` | 回滚并还原暂存所属对象 |
| GET | `/api/operations` | 双入口操作日志 |
