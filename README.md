# 20261204

Repository initialized for 20261204.

## 嵌入组件权限中介（Go mock）

宿主页面为每个嵌入组件实例签发短期能力令牌；组件运行在沙箱 iframe 内，通过受控
`postMessage` 申请 `file:pick` / `download` / `toast` 三类权限，由 Go mock API 统一中介。

### 运行

```sh
go run ./cmd/server          # 默认 :8080，可用 PORT=8091 覆盖
# 浏览器打开 http://localhost:8080/host.html
```

### 测试与冒烟

```sh
go test ./...                # 单元 + HTTP 集成测试
BASE=http://127.0.0.1:8091 bash scripts/smoke.sh   # 端到端 curl 冒烟
```

### 行为要点（对应需求）

- 令牌与插件实例和有效期绑定（`instanceId` + TTL）；组件重建或页面刷新走
  `rebuild`，签发新实例身份与新令牌，旧令牌被撤销、不被继承。
- 令牌过期后，携带该令牌的申请被拒绝（403）；过期的待决申请以 `expired` 进入历史。
- 用户拒绝单次申请只影响该请求，其他已授权能力继续有效（按能力独立累计授权）。
- 宿主关闭沙箱：未完成申请标记 `invalidated`，令牌撤销，临时资源一并 `released`。
- 嵌入组环节每轮执行生成独立 run 身份；两个视图读取同一版本号保持同步。
- 出错场景候选保留原 `requestId`；草稿带 `ownerId` 归属，仅归属方可继续处理。

### 结构

- `internal/mediator` — 能力令牌、权限申请、历史、沙箱与临时资源生命周期
- `internal/embedgroup` — 执行轮次、双视图版本同步、出错候选、归属草稿
- `internal/api` — HTTP mock API（`/api/...`），见下方端点
- `internal/web/static` — 宿主页面与沙箱组件（`go:embed` 打进单一二进制）
- `cmd/server` — 服务入口；`scripts/smoke.sh` — 端到端冒烟脚本

### 主要端点

- 沙箱：`POST /api/sandboxes`、`POST /api/sandboxes/{id}/rebuild`、`POST /api/sandboxes/{id}/close`
- 令牌：`POST /api/tokens`、`POST /api/permissions/requests/expire`
- 权限：`POST /api/permissions/requests`、`.../grant`、`.../deny`、`GET /api/permissions/history`、`GET /api/permissions/grants`
- 嵌入组：`POST /api/embed-group/runs`、`.../candidates`、`POST /api/embed-group/drafts`、`.../continue`、`GET /api/embed-group/views`
