# 本地网页摘录标注器

在隔离页面中选择文本并保存引文、标题路径与来源身份的本地 Web 应用。
Go 标准库实现响应服务（带可配置延迟，便于前后端对账），前端为零依赖原生
HTML/CSS/JS，无构建步骤。

## 运行

```bash
go run ./cmd/server
# 或
go build -o annotator ./cmd/server && PORT=8080 ./annotator
```

打开 http://localhost:8080 即可使用。环境变量：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `PORT` | `8080` | 监听端口 |
| `DATA_PATH` | `data/excerpts.json` | 摘录持久化文件（原子重写） |
| `RESPONSE_DELAY_MS` | `400` | API 默认响应延迟（毫秒） |

每个请求还可用 `X-Delay-Ms` 头单独覆盖延迟，用 `X-Request-Id` 头传入
追踪 ID；服务端原样回传 `X-Request-Id`，并通过 `X-Server-Delay-Ms`
返回实际延迟，供前后端对账。

## 需求落实

- **隔离页面选文本**：来源页面在 `<iframe sandbox="allow-scripts">` 中加载，
  页面自身脚本可运行但无法访问主应用、Cookie 或存储。
- **摘录三要素**：每条摘录同时保存可见文本 `text`、标题路径 `titlePath`
  （页面标题 > 章节标题）、来源身份 `sourceId` 与来源路径 `sourcePath`。
- **结构改变后重新定位**：定位器同时保存 XPath 偏移与引文前后上下文
  （`prefix`/`suffix`）。XPath 失败时按“前缀+引文+后缀”在当前页面纯文本
  中分层回退匹配，再映射回文本节点。
- **失效保留与标记**：所有策略都找不到引文时，摘录内容完整保留，仅把
  `status` 回写为 `stale`，列表中红色标识并说明原因。
- **同名页面不混淆**：两个《产品手册》示例页（`handbook/alpha`、
  `handbook/beta`）拥有不同 `sourceId`，摘录按来源身份过滤，锚点键为
  `sourceId#excerptId`，物理目录也相互独立。
- **失效删除明确确认**：删除任何摘录都弹确认对话框；失效摘录额外要求
  勾选“我已知晓”复选框后确认按钮才可用。
- **安全导出**：
  - `GET /api/export?format=txt` 返回 `text/plain`，剥离 `<script>` 与
    所有标签，残留尖括号转全角 `＜＞`。
  - `GET /api/export` 返回安全笔记 JSON，脚本与标签先剥离，残留 `< > &`
    以 `\u003c` 等转义输出，原始字节中不存在可解析的 HTML 标签。
- **快速切换/中断保留前一版本**：切换目标时 `AbortController` 中断上一轮
  加载请求，配合代次令牌（generation token）丢弃过期响应；新视图就绪前
  界面与 `viewSnapshot` 保持上一版本完整数据。保存中的写请求不中断，
  完成后按代次与来源身份决定是否入账，避免半截状态。
- **延迟响应与对账**：所有 `/api/` 请求经过延迟中间件，响应头携带请求 ID
  与实际延迟毫秒数，界面状态栏同步展示。

## 目录结构

```
cmd/server/              服务入口、路由与安全头
internal/api/            处理器、延迟中间件、导出净化器、来源版本路由
internal/store/          摘录存储（互斥锁 + 原子写盘）
internal/webassets/web/  嵌入式前端与示例来源页面
  app/anchor-core.js     纯函数锚定逻辑（Node 可直接测试）
  app/anchor-dom.js      XPath/Range/重定位/高亮（DOM 层）
  app/app.js             UI 控制器、中断与代次管理、导出
  pages/                 两个同名来源及 alpha 的 v1/v2/v3 三个版本
tests/                   Node 测试与零依赖 DOM 夹具
```

## 测试

```bash
go test ./...      # 存储、延迟中间件、导出净化器
npm test           # 锚定核心与 DOM 重定位（13 个用例，零外部依赖）
```

## 手动验证场景

1. 在 alpha `v1` 选择“每个模块只负责单一职责”并保存，页面出现高亮。
2. 切换到 `v2`（标签结构完全改变）：摘录通过上下文重新定位，保持有效。
3. 切换到 `v3`（引文已删除）：摘录标记为失效但内容保留，删除需勾选确认。
4. 切换到同名的 beta 页面：看不到 alpha 的摘录，反之亦然。
5. 快速来回切换来源：旧请求被中断，界面始终保留最近一个完整版本。
6. 点击两种导出，检查文件中不存在 `<script>` 或任何 HTML 标签。
