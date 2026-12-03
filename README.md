# 20261204

Repository initialized for 20261204.

## 无障碍整改计划模块

纯 Go 标准库实现的无障碍整改计划流程，包含领域服务、带故障注入的 mock server、
失败重试客户端与并行入口的迟到响应防护。

```bash
go test ./...           # 全部测试（领域规则、HTTP 映射、重试、并行入口）
go test -race ./...     # 竞态检测
go run ./cmd/mockserver # 启动 mock server，默认 :8080，MOCK_SERVER_ADDR 可改地址
```

核心能力与设计细节见 `docs/design.md`：

- 审查发现按页面与严重程度分组，支持 critical → major → minor 阶段审查
- 同一问题被多个计划引用时，计划项与完成条件各自独立，关闭/完成互不影响
- 复核失败恢复整改状态并阻止计划关闭（`422 REVIEW_FAILED` / `409 CLOSE_BLOCKED`）
- 证据软删除并让全部依赖项回到待复核，历史只追加保留
- mock server 可注入 `503` 瞬时故障，客户端指数退避重试并返回明确状态
- 多入口并行时旧响应转入历史，迟到响应不能覆盖已确认的 `done`/`closed`
