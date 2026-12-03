# 20261204

Repository initialized for 20261204.

## 内容隔离队列（content isolation queue）

Go 数据服务，为“内容隔环节界面”提供待预览 HTML / SVG / Markdown 的
隔离处理：每个任务依次完成 **清洗 → 预览 → 人工放行**，拥有独立的清洗
状态与人工决定。

### 运行

```sh
go run .                      # 监听 :8080
go run . -demo                # 本地演示：超时后重试、拒绝清除、关队列保留
go test -race ./...           # 测试
```

### 接口

- `POST /tasks` `{owner,type,content}` 提交隔离任务（type: html/svg/markdown）
- `GET /tasks` / `GET /tasks/{id}` 查询任务状态
- `POST /tasks/{id}/preview` 获取清洗后预览（写入本次会话缓存，头 `X-Session`）
- `POST /tasks/{id}/approve` / `POST /tasks/{id}/reject` 人工放行 / 拒绝
- `POST /tasks/{id}/retry` 重试：生成新任务（`replaces` 指向旧任务）
- `POST /tasks/{id}/continue` 继续操作：成功或失败都清理本次会话缓存
- `GET /tasks/{id}/open` 打开放行内容；被拒绝的内容一律 `410 Gone`
- `POST /queue/close` 关闭队列：未完成任务保留归属（`retained`），新提交 `409`
- `GET /queue` 队列状态汇总

### 行为保证

- 单任务清洗失败/超时/panic 不阻塞其他任务与后续队列。
- 人工拒绝后，原始与清洗内容立即从历史与所有会话缓存中清除，
  任何入口（open/preview/retry）都无法重新打开。
- 重试生成全新任务，不复用旧任务状态。
- 关闭队列时未完成任务保留归属人，不静默丢弃。
