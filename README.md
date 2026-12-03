# 20261204

Repository initialized for 20261204.

## 可嵌入代码演示查看器

在隔离 iframe 中运行用户编辑的 HTML/CSS/JS，控制台事件经受限消息桥回传；
附带 Go 实现的接口模拟器（约定字段输出、可独立取消）。

### 运行

```sh
go build -o demoviewer . && ./demoviewer   # 默认 :8090，可用 PORT 覆盖
```

打开 http://localhost:8090 即可使用。

### 隔离与安全

- 预览 iframe 仅带 `sandbox="allow-scripts"`：opaque origin，演示代码无法访问宿主 DOM 与 localStorage。
- 控制台事件由注入探针经 `postMessage` 上报；宿主只接受当前活动实例、符合桥协议结构的消息，并限长限量。
- 「停止」销毁 iframe 实例，终止无限循环并释放资源；「运行」总是创建全新实例。
- 编辑器草稿存于宿主 localStorage，运行/停止不触碰编辑器 DOM，草稿、滚动、焦点均不丢失。

### 接口模拟器 API

- `POST /api/tasks` `{"owner":"..."}` — 创建可独立取消的模拟任务。
- `GET /api/tasks/{id}/events` — SSE 流，约定字段：`task_id/owner/seq/status/message/ts`。
- `POST /api/tasks/{id}/cancel` — 取消指定任务，不影响其它任务。
- `POST /api/stage` — 暂存演示内容，`owner`（所属对象）必填，缺失返回 400。
- `GET /api/stage` — 列出暂存内容。

### 测试

```sh
go test ./...        # 服务端：取消、终态事件、暂存归属约束
node test/smoke.js   # 前端：沙箱属性、消息桥过滤、停止释放、草稿保留
```
