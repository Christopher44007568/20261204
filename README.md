# SVG Lockroom

一个本地优先的 SVG 上传安全查看器。文件先由 Go 服务逐项检查脚本、事件属性、外部图片、外部字体和嵌入内容，再通过清洗后的确认节点生成隔离预览。原始 SVG 文本不会进入主页面 DOM。

## 运行

需要 Go 1.27+。

```bash
go run . -addr 127.0.0.1:8080
```

打开 <http://127.0.0.1:8080>。页面内置“风险样本”和“安全样本”，可以快速观察检查、隔离预览、缩放、平移和导出行为。

测试：

```bash
go test -race ./...
go vet ./...
```

## 工作方式

1. 浏览器只把文件读成只读文本，不将上传内容插入任何主页面元素。
2. `POST /api/inspect` 在 Go 中解析 XML 令牌流，按风险类别检查并返回检查明细。
3. 危险子树、事件属性、外部 URL 和远程 CSS 引用会被整体移除或禁用。
4. 只有 `confirmed: true` 且全部检查均未失败时，浏览器才会把清洗结果放入 `sandbox=""`、无脚本权限的独立 iframe。
5. 缩放会同步修改 iframe 的实际宽高，平移只移动同一块完整画布；矢量内容会按画布尺寸重新布局。
6. 导出使用服务端清洗后的字符串，仅包含确认节点，不会回退到原始文件。

模式切换（“安全模式”/“仅导出”）不会重新发起检查，也不会改变原始文件。服务端接口不接收模式字段，因此并发检查的返回值不会覆盖页面选择。

## API

`POST /api/inspect` 接受 `multipart/form-data`：

- `file` 或 `svg`：SVG 文件，最大 8 MB。
- `key`：稳定幂等键，可选；未提供时服务端按请求内容生成。
- `Idempotency-Key` 请求头也受支持，并优先于表单中的 `key`。

也接受 `application/json`：

```json
{
  "fileName": "graphic.svg",
  "svg": "<svg ...>...</svg>",
  "key": "stable-retry-key"
}
```

响应包括 `checks`、`findings`、`confirmed`、`sanitizedSvg`、画布尺寸、确认节点数以及原始/清洗 SHA-256。每个请求独立计算，不使用会话级预览状态。

### 幂等与部分失败

- 同一幂等键的并发请求共享一次检查和同一份返回值；后续请求带 `Idempotent-Replay: true`。
- 已完成结果会短期缓存，重试不会追加风险明细或重复应用结果。
- 如果部分检查失败，失败项会单独标记；已成功项的明细保留，且不会生成预览或导出。
- 前端重试沿用同一个幂等键；并发点击重试由 `scanInFlight` 阻止，新的上传也不会接收旧请求的迟到响应。

## 安全边界

- 主页面 CSP 禁止外部连接，应用本身不加载远程字体或图片。
- 隔离 iframe 使用 `sandbox=""`，没有脚本、同源、导航或弹窗权限。
- iframe 内部 CSP 为 `default-src 'none'`，仅允许内联样式与 `data:` 图片；外部图片和字体默认不会发出请求。
- 服务端删除 `script`、`foreignObject`、iframe/object 等危险子树，移除全部 `on*` 属性，并清洗 CSS `@import`、`@font-face` 和外部 `url()`。
- 仅保留内部片段引用（如 `url(#gradient)`）和安全的 data raster 图片；`data:image/svg+xml` 等可执行载荷会移除。
- 服务端添加 `nosniff`、拒绝页面被嵌套、限制上传体积，并使用严格的 XML 解码。

## 文件

- `main.go`：HTTP 服务、上传解析、幂等请求协调。
- `sanitizer.go`：XML 检查、清洗、CSS/URL 处理和画布元数据。
- `web/app.js`：检查状态机、模式切换、隔离帧渲染、缩放平移、导出。
- `web/index.html`、`web/styles.css`：界面。
- `sanitizer_test.go`、`server_test.go`：清洗与并发重试测试。
