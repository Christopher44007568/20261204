# 采购合规问卷样例

按采购类别与金额动态展示控制项的采购合规问卷：Go 提供规则引擎与采购合同环节样例接口，
原生 HTML/CSS/JavaScript 提供界面，无第三方运行时依赖。

## 运行与测试

```bash
make run          # 启动服务，默认 http://localhost:8080
make test         # Go 单测 + 前端纯逻辑 Node 单测
go test ./...     # 仅后端测试
node --test web/lib/compliance.test.js
```

指定端口或仅启动 API：

```bash
go run ./cmd/server -addr :8080 -static web
```

## 规则模型

- 采购类别：`goods` 货物、`service` 服务、`works` 工程；类别专属控制项对不匹配类别隐藏。
- 金额分支：低于 50 万为 L1，50 万（含）至 500 万为 L2，500 万（含）以上为 L3。
- 风险分：当前可见控制项分数累计，分数线（45/140）单独分级，与金额分支取更严格者。
- 定点重算：等级变化改变可见项，可见项改变风险分，迭代到分支稳定。
- 部分控制项带 `requiresExplain`，被风险分支触发后必须填写附加说明。

## 样例接口

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查 |
| GET | `/api/rules/catalog` | 控制项目录与阈值 |
| POST | `/api/rules/evaluate` | 按类别/金额/历史作答返回风险分支与控制项状态 |
| POST | `/api/rules/submit` | 服务端复核必填项与附加说明 |
| GET | `/api/contracts/business-keys` | 模拟业务键列表 |
| GET | `/api/contracts/{businessKey}` | 按业务键返回合同记录、明确状态与同步统计 |
| POST | `/api/contracts/{businessKey}/filter` | 过滤视图，只隐藏可见行，不改底层数据 |
| POST | `/api/contracts/{businessKey}/lines/{lineID}/status` | 修改合同行状态并重算统计 |
| POST | `/api/contracts/{businessKey}/checkpoints` | 创建检查点快照 |
| GET | `/api/contracts/{businessKey}/checkpoints` | 检查点列表 |
| POST | `/api/contracts/{businessKey}/rollback/{checkpointID}` | 回退旧检查点并重算统计 |

## 关键行为保证

- 金额修改后立即重新评估：风险分支、可见控制项、必填项与附加说明同步变化（`internal/rules/engine.go`）。
- 新必填项追踪：分支变化产生的新必填项被单独标记，即使所在环节折叠也出现在导航摘要；
  批量跳转总是先定位未查看必填项并自动展开折叠环节，未查看项无法被跳过（`web/app.js`、`web/lib/compliance.js`）。
- 提交双保险：前端校验未查看/未作答/缺少附加说明，后端 `/api/rules/submit` 按当前金额与类别再次复核。
- 兼容答案保留：作答按控制项 ID 保存在独立 map 中，分支切换只改变可见性，历史作答与说明不被清空；
  批量填写跳过已有作答，只处理可见且符合规则的项。
- 合同同步口径：只有 `synced` 计入已同步，`pending_review`（待审草稿）永远独立计数；
  回退检查点后按快照重新统计，待审草稿不会被计作已同步（`internal/contract`）。
- 双视图过滤：两个视图持有各自过滤条件，过滤仅隐藏视图可见行，底层合同行不变，可同时使用。

## 目录结构

```text
cmd/server/             服务入口
internal/rules/         控制项目录、风险引擎、提交复核与单测
internal/contract/      合同模拟存储、状态、检查点/回退、过滤与单测
internal/api/           HTTP 路由与集成测试
web/                    前端页面、样式与可独立单测的纯逻辑模块
```
