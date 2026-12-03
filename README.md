# 邮件模板安全检查器（emailsafe）

纯 Go 标准库实现的本地邮件 HTML 模板安全检查器与修复工作台，**零第三方依赖、零网络调用**。

## 能力概览

对本地 HTML 模板执行五类检查，并为每个问题给出可直接应用的替换建议：

| 类别 | 检查内容 |
| --- | --- |
| `script` | `<script>` 块、`on*` 事件属性、`javascript:`/`vbscript:`/`data:text/html` 协议、`<iframe>`/`<object>`/`<embed>` |
| `form` | `<form>` 标签、可提交的 `<button>`/`<input type="submit|image|reset">` |
| `dangerous_css` | `expression()`、`behavior`、`-moz-binding`、`@import`、外部 `url()`、`position:fixed` |
| `external_link` | `href`/`src`/`action` 等属性及 `<style>` 中的远程链接与外部资源 |
| `tracking` | 跟踪像素/信标端点、零尺寸或隐藏元素、隐藏跟踪输入（与外部资源**分别标记**） |

## 安全与流程保证

- **安全预览不发请求**：扫描器与会话层不 import 任何网络包；预览仅写本地临时文件，响应中 `external_requests_made=0`。
- **预览与再扫描一致**：预览与确认修复共用同一个中和管线 `scanner.ApplyFixes`，修复后再扫描的剩余问题数与预览严格相等，否则拒绝确认（`ErrPreviewMismatch`）。
- **规则冲突可见**：每条问题记录所有命中规则与最终采用项。默认拒绝规则优先级 100，示例信任名单规则优先级 50；同优先级时 deny 胜过 allow。
- **取消即恢复**：取消修复轮次会还原该轮起始模板，磁盘文件不变。
- **确认后控件无害化**：保留的表单控件被改写为 `type="button"` 并加 `disabled`，`<form>` 转为无语义 `<div>`，不能提交或执行。
- **每轮销毁专属状态**：每轮修复的工作副本、选择集合、预览字节与临时文件在确认、取消或被新轮次替换时全部销毁，不复用、不泄漏。
- **本地协议不误报**：`about:blank`、`mailto:`、`tel:`、`cid:`、内联 `data:image/*` 不视为外部资源。

## 目录结构

```
cmd/secscan            CLI 入口（scan / preview / fix / serve）
internal/scanner       本地扫描、规则冲突决策、替换建议、修复/预览中和管线
internal/mockapi       Go HTTP mock API：空结果样例 + 明确状态，自身不外呼
internal/session       修复会话：轮次专属状态、预览、取消恢复、确认、销毁
testdata/templates     覆盖五类问题的示例模板
```

## 用法

```bash
# 本地扫描（JSON 可选）
go run ./cmd/secscan scan testdata/templates/newsletter.html
go run ./cmd/secscan scan -json testdata/templates/newsletter.html

# 离线安全预览（写入中和后的 HTML，不发起任何外部请求）
go run ./cmd/secscan preview -o preview.html testdata/templates/newsletter.html

# 交互式修复：p 预览 / t <id> on|off 切换 / c 确认 / x 取消恢复 / l 列表
go run ./cmd/secscan fix testdata/templates/newsletter.html

# 非交互（脚本/CI）一次性预览并确认
go run ./cmd/secscan fix -auto -o fixed.html testdata/templates/newsletter.html

# 启动 mock API（默认仅监听 127.0.0.1）
go run ./cmd/secscan serve -addr 127.0.0.1:8641
```

mock 端点：

- `GET /healthz`：明确 `ready` 状态
- `POST /api/v1/templates/scan`：返回空结果样例，`state=clean`、`total_issues=0`、`offline=true`、`external_calls_made=0`
- `GET /api/v1/templates/scan/empty`：固定空结果样例

## 测试

```bash
go test ./...
```

测试覆盖：五类检查、跟踪与外部资源分别标记、规则冲突最终采用项、预览/确认剩余数一致、用户替换后再扫描、取消恢复、确认后控件不可执行、每轮专属状态销毁、mock 空结果与明确状态。
