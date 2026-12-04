package html2md

// fullFixture 覆盖标题、列表、表格、链接、代码块、引用、图片，
// 以及脚本/框架/元数据/隐藏跟踪/跟踪像素/危险协议链接/事件属性。
const fullFixture = `<!DOCTYPE html>
<html><head><title>文档标题</title>
<script>alert(1)</script>
<style>body{display:none}</style>
<meta charset="utf-8">
<link rel="stylesheet" href="/x.css">
<base href="https://example.com/">
</head><body>
<h1>标题 H1</h1>
<h2>副标题 <em>斜体</em></h2>
<p>段落 with <strong>加粗</strong> and <a href="https://example.com/p">普通链接</a> and <code>inline code</code>.</p>
<p><a href="javascript:alert(1)">危险链接文本保留</a></p>
<ul><li>第一项</li><li>第二项<ul><li>嵌套项</li></ul></li></ul>
<ol start="3"><li>第三</li><li>第四</li></ol>
<table><thead><tr><th>姓名</th><th>分数</th></tr></thead>
<tbody><tr><td>张三</td><td>90</td></tr>
<tr><td>李四</td><td><code>x|y</code></td></tr></tbody></table>
<pre><code class="language-go">package main
func main() {
  s := "a &amp; b &lt;c&gt;"
  // &lt;a href="x"&gt;not a link&lt;/a&gt;
}</code></pre>
<blockquote>引用一行</blockquote>
<hr>
<img src="/logo.png" alt="Logo">
<div style="display:none"><span>隐藏跟踪 div</span></div>
<img src="https://t.example.com/pixel.gif" width="1" height="1">
<div class="tracking-pixel" style="visibility:hidden">tracker</div>
<iframe src="https://evil.example.com"></iframe>
<p onclick="steal()">点击我</p>
</body></html>`

const codeLinkFixture = `<p><a href="https://e.com"><code>fn()</code></a></p>
<pre><code>[not a link](https://x.example) and **not bold** &amp; co</code></pre>
<p><code>a` + "`" + `b</code></p>`

const escapeFixture = `<p>A &amp; B &lt; C &gt; D</p>
<p>Price *x* and _y_ and [z] and ` + "`code`" + ` and a\b</p>
<p># 不是标题</p>`
