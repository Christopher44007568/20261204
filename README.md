# 20261204

Repository initialized for 20261204.

## CSS 主题变量安全导入器

从本地样式片段中安全导入设计变量，包含 Go 模拟服务与原生前端。

### 运行

```sh
go build -o themeimporter ./server
ADDR=:8181 ./themeimporter   # 默认 :8080
# 打开 http://localhost:8181
```

### 测试

```sh
go test ./server/
node --test test/*.test.mjs
```

### 结构

- `server/` — Go 模拟服务：`POST /api/theme-import/parse|commit|cancel`、`GET /api/theme-import/status`，约定字段 `requestId/variables/rejected/warnings`，每个导入请求可独立取消。
- `web/js/cssSanitizer.js` — 注释剥离 + 转义解码后的安全过滤（拒绝 `url()`、`expression()`、`javascript:`、危险属性），仅放行 `--color-/--space-/--spacing-/--radius-/--font-/--shadow-` 前缀。
- `web/js/themeStore.js` — 基于真实 `var()` 引用的依赖图；删除变量只让依赖它且无默认值的组件失效；重算范围随实际变化收缩；导入为事务式，预览失败保留原主题。
- `web/js/app.js` — 导入流程：解析 → 同名变量逐项确认覆盖 → 提交；提交失败回滚原主题。
