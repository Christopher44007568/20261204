# 20261204

Repository initialized for 20261204.

## 本地 iframe 插件宿主

从零实现的本地插件宿主：每个插件用 `plugins/<id>/plugin.json` 声明允许的消息类型、
资源与生命周期参数；宿主在独立源（`:18092`）的沙箱 iframe 中渲染插件，处理加载、
超时、崩溃与卸载，并把每次输入（对象/条件/插件版本）写入服务端追踪日志。

### 运行

```sh
go build -o /tmp/pluginhost-server ./cmd/server
/tmp/pluginhost-server          # 宿主 UI: http://localhost:18090  插件源: http://localhost:18092
```

打开 http://localhost:18090 ，在插件清单中加载插件：

- `clock`：合规插件，可查询接口模拟器、可模拟崩溃（心跳超时）
- `rogue-msg`：发送未声明消息，被宿主立即终止隔离
- `rogue-origin`：经 srcdoc 子框架伪造来源，被宿主立即终止隔离
- `hang`：永不握手，触发加载超时被终止

页面上方可切换接口模拟器健康/失败；`/api/replay?seq=N` 可回放同一结果。
插件失败后在右侧“失败定位”面板可看到输入来源（对象/条件）与插件版本。

### 测试

```sh
go test ./...                            # 模拟器确定性/模式切换/回放、追踪存储
node --test 'web/tests/*.test.mjs'       # 宿主核心：隔离、清理、迟到事件丢弃
```

### 结构

- `cmd/server/main.go` — 双端口服务器（宿主源 + 插件源）与 API
- `internal/sim/` — 确定性接口模拟器（健康/失败切换、结果回放）
- `internal/trace/` — 服务端追踪日志（输入来源与版本定位）
- `web/host-core.js` — 宿主核心状态机（实例/令牌/校验/清理，无 DOM）
- `web/host.js` — DOM 胶水：iframe 渲染、消息路由、心跳、资源代理
- `plugins/_sdk/plugin-sdk.js` — 插件侧握手/心跳/消息 SDK
