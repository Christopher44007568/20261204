# 外部资源阻断预览器

默认阻断 HTML 中的远程图片、字体和背景资源，只展示占位与来源域名；
用户可按“域名 + 资源类型”单独放行，所有状态只对当前文档生效。

## 目录结构

```
web/
  previewer/
    scanner.js      # 纯函数：扫描 HTML/CSS 中的远程资源并分类
    session.js      # 单文档放行集合（域名 + 类型联合 key）
    processor.js    # 增量处理器：规则变更只重处理受影响资源
    dom-renderer.js # 浏览器渲染：移除外部属性、插入占位、关闭入口
  documents.js      # 两份演示文档
  app.js            # 演示页交互与 Go 服务对接
  index.html / styles.css
go-service/
  internal/
    api/            # HTTP 服务：受控样例、零结果/失败、版本回滚
    version/        # 带检查点的版本存储（回滚保留更新的数据）
  cmd/server/       # 入口
test/               # Node 内置测试运行器用例（25 个）
```

## 运行

```bash
# 前端与 Go 服务（同一进程托管静态文件）
cd go-service
go run ./cmd/server            # 默认 :8080，网页在 http://localhost:8080/

# 测试
node --test                    # 前端核心 + DOM 行为测试（25 个）
cd go-service && go test ./... # 服务与版本存储测试
```

环境变量：`ERG_ADDR`（监听地址）、`ERG_WEB_DIR`（静态目录，默认 `./web`）。

## 需求落点

- 默认阻断：`DomRenderer.prepare` 移除 `src`/`href`/`style` 外部属性，
  并把 `<style>` 中的 `url(远程)` 替换为 `about:blank#erg-blocked-*`，
  占位只显示资源类型与来源域名。
- 按域名放行、类型独立：`PreviewSession` 以 `域名|类型` 为 key，
  同域名的 image/font/background 分别判断（`test/processor.test.js`）。
- 增量重处理：`allowDomainType`/`revokeDomainType` 仅返回匹配资源，
  处理器只对这些资源调用 `open`/`close`，其他占位不变。
- 文档隔离：切换文档时新建 `PreviewSession` 与处理器，放行集合不持久化、
  不影响其他文档（`test/integration.test.js`）。
- 单个重载：`reloadOne` 只更新目标占位；失败时状态置为 `error`，
  调用 `markError` 在原占位上叠加错误，来源域名不被擦除。
- 取消放行：`revokeDomainType` 会关闭规则放行与单次重载打开的全部入口，
  重新阻断并恢复占位。
- Go 受控响应：
  - `GET /api/sample` 固定返回受控样例；`empty=1` 返回 200 + `status=empty`
    （零结果），`fail=1` 返回 502 + `status=error`（请求失败），两者可区分。
  - `GET /api/external-resource?fail=1` 模拟单个资源取数失败。
- 版本回滚：检查点保存数据快照；回滚时 `UpdatedAt` 晚于检查点的记录
  （更新的新值、之后发生的删除）原样保留，其余恢复快照值，
  见 `go-service/internal/version/store.go` 的 `Rollback`。

## 关键 API

- `GET /api/sample?type=&q=&empty=1&fail=1`
- `GET /api/external-resource?url=&fail=1`
- `POST /api/version/records`、`DELETE /api/version/records/{key}`
- `POST /api/version/checkpoints`、`POST /api/version/rollback/{id}`
