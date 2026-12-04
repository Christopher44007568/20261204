# Markdown 安全预览编辑器

基于 Go 标准库的 Markdown 安全预览服务，包含隔离 iframe 编辑器、原始/清洗差异、攻击样例和可复制请求轨迹。

## 运行

```bash
go test ./...
PORT=8080 go run .
```

打开 `http://localhost:8080`。可用 `ADDR` 覆盖监听地址，例如 `ADDR=127.0.0.1:9000 go run .`。

## 安全边界

- 只输出白名单 Markdown 结构：标题、列表、表格、引用、代码围栏和受限链接。
- 原始 HTML 标签、`on*` 内联事件和危险协议全部在服务端清洗。
- URL 会经过 HTML 实体解码和多轮百分号解码，再按 `http`、`https`、`mailto`、页内锚点白名单校验。
- 代码围栏内容整体 HTML 转义，其中的 `<script>` 等标签只会显示为文字。
- 预览 HTML 写入 `sandbox="allow-same-origin"`（无脚本权限）的 iframe，并同时设置 CSP。
- 原始 Markdown 始终以 textarea/pre 文本保存和展示，不注入 DOM。关闭预览只改变右侧显示，不改正文。
- 每个响应同时保留 `sources.original` 和 `sources.sanitized`；同一来源若返回不同哈希，界面保留两份来源供核对。

## 增量扫描

渲染器按 Markdown 块计算哈希并缓存结果。编辑器发送 `previousHash` 后，请求标记为 `incremental`，未变化的块在 `scan.fragments` 中显示为 `reused`，只对受影响片段执行 `rescanned`。

## API

- `GET /api/health`：服务状态和代理超时。
- `GET /api/samples`：内置安全语法与攻击样例。
- `POST /api/preview`：请求体为 `{"source":"...","revision":"...","previousHash":"..."}`。

预览响应包含清洗后的 `html`、清洗发现、分片扫描、耗时、超时阈值、请求编号以及原始/清洗两份来源。界面“请求轨迹”页会显示可直接复现的 cURL 和精简 JSON；发生超时或网络错误时保留上一份成功预览。
