# 20261204

Repository initialized for 20261204.

## linkrewriter — 本地内容包链接重写器

把内容包中页面、图片、附件之间的旧路径按映射表重写为新路径，并在隔离预览中验证跳转。全部输出为内存 overlay 与 JSON 报告，**不修改磁盘上的内容包，不访问外部网络**。

### 构建与测试

```sh
go build ./...
go test ./...
```

### 用法

```sh
# 全量重写，输出报告与运行日志
go run ./cmd/linkrewriter run -pack PACK_DIR -mappings mappings.json -report report.json -journal journal.json

# 隔离预览（仅绑定 127.0.0.1）；-check 校验所有内部跳转后退出
go run ./cmd/linkrewriter preview -pack PACK_DIR -mappings mappings.json [-check]

# 导入旧映射数据（每次处理记录数据出处与出错步骤）
go run ./cmd/linkrewriter import -pack PACK_DIR -mappings old.json -journal journal.json

# 重放旧日志中的映射并重新处理
go run ./cmd/linkrewriter replay -pack PACK_DIR -journal old-journal.json -mappings old.json -out new-journal.json
```

### 行为约定

- **路径归一化**：映射匹配忽略大小写，支持相对路径（按所在页面目录解析），折叠重复目录段与多余分隔符（`internal/mapping/store.go`）。
- **冲突待确认**：两个旧路径归一化后指向同一新目标时，后到的映射不生效，双方进入待确认清单，确认后才应用。
- **未映射进清单**：未映射链接保留原文并进入报告 `unmapped` 清单，可在预览 `/__manifest` 查看；不会为其生成新文件或覆盖已有内容。
- **增量重算**：`Engine.UpdateMapping` 只重算依赖该映射的链接；`Engine.CancelUpdate` 恢复该映射的上一个目标。
- **可恢复**：`Engine.Snapshot` / `Engine.Restore` 回滚 overlay；报告仍保留差异来源（`mapping_source`）与未处理位置（`unprocessed`）。
- **网络隔离**：外部交互只经过 `netstub.Fetcher` 接口，默认实现拒绝一切外部请求，仅放行预览用的回环地址。
- **日志溯源**：每次运行（run/update/cancel/restore/import/replay）都记录数据出处 `source`，失败时记录出错步骤 `error_step`。
