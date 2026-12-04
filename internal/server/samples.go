package server

import "net/http"

// Sample 是接口桩内置的边界样例，前端“载入示例”与 API 验收可共用同一批素材。
type Sample struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	HTML  string `json:"html"`
}

func defaultSamples() []Sample {
	return []Sample{
		{
			ID:    "article",
			Title: "新闻文章（常规映射）",
			HTML: `<article>
<h1>安全转换产品发布</h1>
<p>本次更新支持 <strong>标题</strong>、<em>列表</em>、表格与代码块映射，详见 <a href="https://example.com/docs">官方文档</a>。</p>
<h2>功能清单</h2>
<ul><li>危险节点先行移除</li><li>丢弃节点逐条给出原因</li><li>预览与 Markdown 同源</li></ul>
<blockquote>转换管线：清洗 → 映射 → 校验。</blockquote>
<pre><code class="language-bash">go run .</code></pre>
</article>`,
		},
		{
			ID:    "boundary",
			Title: "安全边界（陷阱全集）",
			HTML:  boundarySampleHTML,
		},
	}
}

const boundarySampleHTML = `<!DOCTYPE html>
<html><head><meta charset="utf-8"><title>边界用例</title>
<script>window.__track=()=>fetch('/collect')</script>
<style>.x{color:red}</style>
</head><body>
<h1>边界 <em>用例</em></h1>
<p>含 <a href="https://example.com">安全链接</a> 与 <a href="javascript:alert(1)">脚本链接</a>，行内代码 <code>a|b &amp; c</code>。</p>
<table><thead><tr><th>项</th><th>值</th></tr></thead><tbody>
<tr><td>管道</td><td><code>x|y</code></td></tr>
<tr><td>链接文本里的代码</td><td><a href="https://e.com"><code>fn()</code></a></td></tr>
</tbody></table>
<pre><code class="language-go">// 下面的内容必须保持为代码
const msg = "<a href=\"x\">not link</a> [y](z) **bold**"
println(msg)</code></pre>
<ul><li>甲</li><li>乙<ol><li>嵌套有序</li></ol></li></ul>
<img src="/assets/logo.svg" alt="转换标志">
<img src="https://track.example.com/pixel.gif" width="1" height="1" alt="">
<div style="display:none"> invisible tracker <span data-tracking="1">token</span></div>
<iframe src="https://ads.example.com/frame"></iframe>
<p onclick="alert(1)">可点击文本</p>
</body></html>`

func (s *Server) handleSamples(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "samples": defaultSamples()})
}
