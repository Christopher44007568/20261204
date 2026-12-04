package policy

// SeedDocument 是本地联调的示例文档：四类嵌入齐备，
// 其中 EMB-005 的声明来源与实际来源不一致，用于演示冲突定位。
func SeedDocument() Document {
	return Document{
		ID:            "doc-seed-0008",
		Title:         "编辑内容嵌入策略 · 示例文档",
		IframeEnabled: true,
		SourceLabel:   "内置示例",
		Embeds: []Embed{
			{
				ID: "EMB-001", Kind: KindVideo, Title: "产品发布会回放",
				Origin: "https://video.cdn.example.com",
				Src:    "https://video.cdn.example.com/embed/launch-2026",
				Declaration: Declaration{
					Sources: []string{"https://video.cdn.example.com"},
					Permissions: map[string]bool{
						PermNetwork: true, PermPlay: true, PermAutoplay: false, PermFullscreen: true,
					},
					FallbackText: "发布会回放暂不可用：来源或播放权限未通过策略，显示静态封面与说明。",
				},
			},
			{
				ID: "EMB-002", Kind: KindCode, Title: "工具函数代码片段",
				Origin:  "inline:",
				Content: "function add(a, b) {\n  return a + b;\n}\nconsole.log('add(2, 3) =', add(2, 3));",
				Declaration: Declaration{
					Sources:      []string{},
					Permissions:  map[string]bool{PermNetwork: false, PermExecute: true},
					FallbackText: "代码片段已停用：运行权限未授予，仅展示静态代码文本。",
				},
			},
			{
				ID: "EMB-003", Kind: KindChart, Title: "季度增长图表",
				Origin:  "https://charts.data.example.com",
				Content: `{"type":"bar","labels":["Q1","Q2","Q3","Q4"],"data":[32,48,39,61]}`,
				Declaration: Declaration{
					Sources: []string{"https://charts.data.example.com"},
					Permissions: map[string]bool{
						PermNetwork: true, PermRender: true, PermDataFetch: true,
					},
					FallbackText: "季度图表不可用：数据来源或渲染权限被策略阻止，显示静态摘要。",
				},
			},
			{
				ID: "EMB-004", Kind: KindIframe, Title: "协作看板嵌入",
				Origin: "https://board.partner.example.com",
				Src:    "https://board.partner.example.com/board/shared",
				Declaration: Declaration{
					Sources: []string{"https://board.partner.example.com"},
					Permissions: map[string]bool{
						PermNetwork: true, PermExecute: true,
						PermFullscreen: false, PermClipboard: false, PermPopup: false,
					},
					FallbackText: "协作看板已降级：iframe 来源或执行权限未被策略允许。",
				},
			},
			{
				// 故意制造来源冲突：实际来源不在声明的允许来源中。
				ID: "EMB-005", Kind: KindIframe, Title: "第三方统计面板",
				Origin: "https://stats.thirdparty.example.org",
				Src:    "https://stats.thirdparty.example.org/panel",
				Declaration: Declaration{
					Sources:      []string{"https://stats.example.com"},
					Permissions:  map[string]bool{PermNetwork: true, PermExecute: true},
					FallbackText: "统计面板来源未获允许，已替换为静态占位。",
				},
			},
		},
	}
}

// SampleImportDocument 是“导入文档”的内置样例：它自带文档级开关与
// 每条嵌入声明，导入时绝不与宿主当前权限合并。
func SampleImportDocument() Document {
	return Document{
		ID:            "doc-import-research",
		Title:         "导入文档 · 外部调研简报",
		IframeEnabled: false, // 导入文档自带的 iframe 开关为关闭
		Imported:      true,
		SourceLabel:   "导入样例 research-brief.json",
		Embeds: []Embed{
			{
				ID: "EMB-201", Kind: KindVideo, Title: "调研访谈视频",
				Origin: "https://media.research.example.net",
				Declaration: Declaration{
					Sources:      []string{"media.research.example.net"},
					Permissions:  map[string]bool{PermNetwork: true, PermPlay: true, PermAutoplay: false},
					FallbackText: "访谈视频来源不在本导入文档的允许列表中时，显示此降级文本。",
				},
			},
			{
				ID: "EMB-202", Kind: KindCode, Title: "数据清洗脚本",
				Origin:  "inline:",
				Content: "const rows = [1, 2, 3];\nconsole.log(rows.map((x) => x * 2));",
				Declaration: Declaration{
					Sources:      []string{},
					Permissions:  map[string]bool{PermNetwork: false, PermExecute: false}, // 导入自带：不允许运行
					FallbackText: "导入的清洗脚本未声明运行权限，按静态代码展示。",
				},
			},
			{
				ID: "EMB-203", Kind: KindIframe, Title: "调研问卷 iframe",
				Origin: "https://survey.research.example.net",
				Declaration: Declaration{
					Sources:      []string{"https://survey.research.example.net"},
					Permissions:  map[string]bool{PermNetwork: true, PermExecute: true},
					FallbackText: "导入文档关闭了 iframe 总开关，问卷已变为静态占位。",
				},
			},
		},
	}
}
