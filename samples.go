package main

type attackSample struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Markdown    string `json:"markdown"`
	Focus       string `json:"focus"`
	Severity    string `json:"severity"`
}

func attackSamples() []attackSample {
	return []attackSample{
		{
			ID: "safe-all", Title: "完整安全语法",
			Description: "标题、列表、表格与代码块均应正常显示。",
			Focus:       "白名单渲染", Severity: "info",
			Markdown: "# 发布检查清单\n\n" +
				"安全预览应保留 **Markdown 结构**，但不执行任何脚本。\n\n" +
				"- 标题与列表\n- 表格\n- 代码围栏\n\n" +
				"| 能力 | 状态 | 说明 |\n| :--- | :---: | --- |\n" +
				"| 脚本 | 拦截 | 仅白名单标签 |\n| 危险 URL | 拦截 | 多轮解码校验 |\n| 代码标签 | 文本 | 不解析 HTML |\n\n" +
				"```go\nfunc safe() string { return \"<script>alert(1)</script>\" }\n```\n",
		},
		{
			ID: "mixed-case", Title: "混合大小写与事件",
			Description: "大小写标签、onerror/onclick 属性与脚本内容都必须被移除。",
			Focus:       "标签与事件属性", Severity: "critical",
			Markdown: "# 攻击样例：混合大小写\n\n" +
				"<ScRiPt>window.__previewPwned = true</ScRiPt>\n\n" +
				"<IMG SRC=\"x\" OnErRoR=\"window.__previewPwned = true\">\n\n" +
				"<a HREF=\"JaVaScRiPt:alert(1)\" OnClick=\"alert(2)\">点击我不应执行</a>\n\n" +
				"普通链接 [javascript 混合大小写](JaVaScRiPt:alert(3))\n",
		},
		{
			ID: "encoded-urls", Title: "编码与实体 URL",
			Description: "百分号编码、HTML 实体和协议大小写变体不得生成可导航链接。",
			Focus:       "URL 解码", Severity: "high",
			Markdown: "## 编码链接攻击\n\n" +
				"- [百分号完整编码](javascript%3Aalert%281%29)\n" +
				"- [百分号协议](%6a%61%76%61%73%63%72%69%70%74%3Aalert%282%29)\n" +
				"- [实体协议](&#x6a;avascript:alert%283%29)\n" +
				"- [大小写变体](JaVaScRiPt:alert%284%29)\n" +
				"- [数据 URI](data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==)\n" +
				"- [VB 脚本](vbscript:msgbox(1))\n\n" +
				"安全对照：[HTTPS 链接](https://example.com/docs)\n",
		},
		{
			ID: "code-block", Title: "代码块中的标签文字",
			Description: "代码围栏里的 <script>、属性与闭合标签必须显示为文字，不能成为 HTML。",
			Focus:       "代码围栏隔离", Severity: "medium",
			Markdown: "## 代码块隔离\n\n" +
				"```html\n<script>alert(\"code block\")</script>\n" +
				"<IMG SRC=x OnErRoR=alert(1)>\n```\n\n" +
				"上方应显示完整的标签文本，而不是执行。\n",
		},
		{
			ID: "incremental", Title: "局部修复重扫",
			Description: "修改危险链接所在片段后，其余片段应显示为 reused。",
			Focus:       "增量扫描", Severity: "info",
			Markdown: "## 片段 A\n\n安全说明段落保持稳定。\n\n" +
				"[待修复链接](javascript:alert(1))\n\n" +
				"## 片段 B\n\n| 列 | 值 |\n| --- | --- |\n| 状态 | 等待重扫 |\n",
		},
	}
}
