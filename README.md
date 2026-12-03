# Isolated Gallery

多实例隔离插件画廊。所有本地插件同时运行在各自的
`<iframe sandbox="allow-scripts">` 中，拥有独立的 opaque origin、全局变量、
权限集合与消息白名单。Go 服务端是实例身份和消息门禁的事实来源，浏览器端用
epoch/token 守卫生命周期，确保暂停、关闭、重建不会串线。

## 快速启动

```bash
go run .
# http://localhost:8080
```

可选环境变量：

```bash
PORT=18111 GALLERY_SEED=0 go run .
```

- `PORT`：监听端口，默认 `8080`。
- `GALLERY_SEED`：默认开启演示数据；设为 `0` 启动空画廊。

## 需求落地

| 需求 | 实现 |
| --- | --- |
| 同时预览多个本地插件 | 5 个内置插件，默认 5 个不同配置实例；可继续新建 |
| 实例权限不同 | 每个实例独立 `permissions`，由 Go 与插件 SDK 双重校验 |
| 消息白名单不同 | 每个实例独立 `allowedMessages`；入站命令和出站事件都检查 |
| 单独暂停/重建/关闭 | 卡片级操作，互不影响 |
| 全局变量与事件隔离 | 每个插件独立 sandbox iframe；全局值如 `window.realmCount` 不共享 |
| 重建权限一致、旧实例清理 | 新 ID + 新 identity + 新 realm nonce；配置克隆；旧 iframe/listener/请求全部销毁 |
| 暂停保留配置但拒收消息 | 服务端返回 `409 instance_paused`；客户端 epoch 递增并中止在途请求 |
| 异常不影响其他实例 | 插件异常只进入自身 runtime；Go panic 被 middleware 捕获 |
| 关闭后迟到回包忽略 | runtime disposed 后响应不写 UI/状态，并写入 ignored 证据 |
| Go 异常路径可核对 | Fault Lab 提供 8 种故障模式，所有响应带 `X-Request-ID` |

## 隔离模型

1. **opaque origin**：iframe 只有 `allow-scripts`，没有 `allow-same-origin`。
   即使两个实例加载同一个插件 URL，它们也是不同的 origin/realm，不能共享
   storage、全局对象或 DOM。
2. **消息来源校验**：父页面只接受 `event.source === iframe.contentWindow`，
   并校验 `channel/instanceId/generation/identity`。旧 iframe 的延迟消息会被丢弃。
3. **双层权限门禁**：入站命令先经过 Go `POST /messages` 校验状态、白名单和权限；
   通过后才 `postMessage` 给插件。插件 SDK 再校验一遍。
4. **生命周期 epoch**：暂停、恢复、销毁都会递增 epoch 或移除监听器。任何在途
   fetch 返回后发现 epoch 已变化，就不会投递命令，也不会更新 UI。
5. **迟到回包审计**：关闭时不会 abort Fault Lab 的延迟请求，以便真实观察回包。
   回包到达后因 runtime 已 disposed 被忽略，并调用
   `POST /api/evidence/ignored` 留下记录。

## 界面

- 每张卡片显示 realm nonce、identity、generation、权限、白名单、事件计数和
  被忽略回包数。
- 点击 `Pause` 只暂停该实例；配置和插件内部状态保留。点击 `Resume` 后继续使用
  同一个 realm。
- 点击 `Rebuild` 会替换整张卡片：旧实例从 Go 注册表删除、旧 iframe 与监听器销毁，
  新实例用同一权限/白名单但新的 ID 和 identity。
- `Close-race demo` 会向选中实例发起一个延迟 Go 请求，在返回前关闭实例，然后展示
  `ignored YES · reply arrived after disposal` 和证据记录。

## API

所有 `/api` 响应携带 `X-Request-ID`。错误统一为：

```json
{
  "error": {
    "code": "message_not_whitelisted",
    "message": "...",
    "requestId": "req_..."
  }
}
```

| Method | Path | 说明 |
| --- | --- | --- |
| `GET` | `/api/plugins` | 插件清单、权限、消息方向与默认值 |
| `GET` | `/api/instances` | 当前实例 |
| `POST` | `/api/instances` | 创建实例：`pluginId/label/permissions/allowedMessages` |
| `POST` | `/api/instances/{id}/pause` | 暂停并保留配置 |
| `POST` | `/api/instances/{id}/resume` | 恢复同一 runtime |
| `POST` | `/api/instances/{id}/rebuild` | 新 ID/identity，克隆权限和白名单 |
| `POST` | `/api/instances/{id}/close` | 删除实例（旧 ID 之后返回 404） |
| `POST` | `/api/instances/{id}/messages` | 入站命令门禁 |
| `POST` | `/api/instances/{id}/events` | 出站事件门禁 |
| `POST` | `/api/instances/{id}/fault` | 故障注入，mode 见 `/api/harness/faults` |
| `GET` | `/api/evidence?instanceId=&limit=` | 请求、故障、忽略回包证据 |
| `POST` | `/api/evidence/ignored` | 客户端记录关闭后忽略的迟到回包 |

### 故障备选

`GET /api/harness/faults` 返回 8 种可核对路径：

| mode | HTTP | 用途 |
| --- | --- | --- |
| `ok` | 200 | 正常对照 |
| `http_503` | 503 | 结构化服务不可用 |
| `malformed_json` | 200 | 故意截断的非法 JSON |
| `empty_204` | 204 | 空响应 |
| `conflict_409` | 409 | 状态冲突 |
| `not_found_404` | 404 | 异常 404，而非删除实例 |
| `panic_500` | 500 | handler panic 被 middleware 捕获 |
| `delay_ok` | 200 | 延迟响应，用于 close-race |

故障只作用于被选中的实例路径。Go handler 的 panic 会被恢复；其他实例的消息
请求仍正常。Fault Lab 控制台显示 status、requestId、耗时、malformed 和 ignored。

## 可核对步骤

### 全局隔离

1. 打开画廊，等待 runtime nonce 出现。
2. 在两个 Counter 实例各点 `+1 local`，确认每个 iframe 的 `window.realmCount` 只变化
   自己的值。
3. 在浏览器 Console 检查 `window.__galleryLab.instance(id)`，每个实例的
   `realmNonce` 与 `identity` 均不同。

### 暂停与重建

1. 暂停任一实例：卡片变为 `paused`；直接调用其 `/messages` 得到 409。
2. 恢复：realm nonce 不变，插件内部计数不变。
3. 重建：卡片 ID 改变，`generation + 1`，权限/白名单不变；旧 ID 请求返回 404；
   新 iframe 的 `window.realmCount` 从 0 开始。

### 关闭后忽略迟到回包

1. Fault Lab 选择目标，mode 选 `Delayed reply`，delay 设为 `1600`。
2. 点 `Close-race demo`。
3. 控制台应显示 `ignored YES · reply arrived after disposal`。
4. 证据面板应出现 `LATE REPLY IGNORED`，其 requestId 与响应一致。

也可在浏览器控制台执行：

```js
await window.__galleryLab.closeRace(instanceId);
await window.__galleryLab.evidence(instanceId);
```

## 开发与验证

```bash
gofmt -l .                # 应无输出
go vet ./...
go test ./...
go run .
```

Go 测试覆盖：

- 不同实例权限/白名单门禁；
- 暂停后 409、配置保留、恢复；
- 重建新 ID/identity、权限一致、旧 ID 404；
- 关闭删除实例；
- 503/409/404/500 panic/204/ malformed 故障路径；
- 故障后相邻实例仍可正常收消息；
- 关闭后 ignored 证据仍可审计。

内置调试接口 `window.__galleryLab` 提供 `snapshot()`、`waitReady(id)`、`create()`、
`send()`、`pause()`、`resume()`、`rebuild()`、`close()`、`fault()`、
`closeRace()` 和 `evidence()`，用于自动化核对。

## 目录

```text
main.go                        HTTP 入口
internal/gallery/              Go 注册表、权限门禁、故障、证据与测试
assets/assets.go               嵌入静态资源
assets/web/index.html          画廊 UI
assets/web/js/                 API、iframe runtime、生命周期守卫
assets/web/sdk/plugin-sdk.js   插件桥，权限/白名单/定时器/健康上报
assets/web/plugins/            5 个本地插件
```

