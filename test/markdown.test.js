import { test } from "node:test";
import assert from "node:assert/strict";
import {
  renderMarkdownToHtml,
  analyzeMarkdown,
  splitTableRow,
  safeUrl,
  escapeHtml,
} from "../web/js/converter.js";

const sampleMarkdown = `# 标题 H1

## 副标题 *斜体*

段落 with **加粗** and [普通链接](https://example.com/p) and \`inline code\`.

[\`fn()\`](https://e.com)

- 第一项
- 第二项
  - 嵌套项

3. 第三
4. 第四

| 姓名 | 分数 |
| --- | --- |
| 张三 | 90 |
| 李四 | \`x|y\` |

\`\`\`go
package main
// <a href="x">not a link</a>
// [y](z)
\`\`\`

> 引用一行

---

![Logo](/logo.png)

用户文本中的 \# 不是标题
`;

test("预览渲染标题、强调、链接与行内代码", () => {
  const html = renderMarkdownToHtml(sampleMarkdown);
  assert.match(html, /<h1>标题 H1<\/h1>/);
  assert.match(html, /<h2>副标题 <em>斜体<\/em><\/h2>/);
  assert.match(html, /<strong>加粗<\/strong>/);
  assert.match(html, /<a href="https:\/\/example\.com\/p"[^>]*>普通链接<\/a>/);
  assert.match(html, /<code>inline code<\/code>/);
  // 链接文本中的代码语义不混淆
  assert.match(html, /<a href="https:\/\/e\.com"[^>]*><code>fn\(\)<\/code><\/a>/);
});

test("表格按 GFM 渲染，代码内管道不拆分单元格", () => {
  const cells = splitTableRow("| 李四 | `x|y` |");
  assert.deepEqual(cells, ["李四", "`x|y`"]);
  const escaped = splitTableRow("| a \\| b |");
  assert.deepEqual(escaped, ["a \\| b"]);

  const html = renderMarkdownToHtml(sampleMarkdown);
  assert.match(html, /<table>/);
  assert.equal((html.match(/<th[>\s]/g) || []).length, 2);
  assert.match(html, /<td>张三<\/td>/);
  assert.match(html, /<td><code>x\|y<\/code><\/td>/);
  assert.match(html, /<th>姓名<\/th>/);
});

test("代码块内容字面量输出并转义，不被映射为链接/HTML", () => {
  const html = renderMarkdownToHtml(sampleMarkdown);
  assert.match(html, /<pre><code class="language-go">/);
  assert.ok(html.includes("&lt;a href=&quot;x&quot;&gt;not a link&lt;/a&gt;"));
  // 代码块内的 [y](z) 不得变成锚点
  const preMatch = html.match(/<pre><code[\s\S]*?<\/code><\/pre>/);
  assert.ok(preMatch, "存在代码块");
  assert.ok(!preMatch[0].includes("<a "));
  assert.ok(preMatch[0].includes("[y](z)"));
});

test("原始 HTML 与危险协议在预览中被中和", () => {
  const html = renderMarkdownToHtml("<p><script>alert(1)</script></p>\n\n[坏链](javascript:alert(1))\n\n[好链](https://example.com)");
  assert.ok(!html.includes("<script>"), "不得输出可执行 script 标签");
  assert.ok(html.includes("&lt;script&gt;"));
  assert.ok(!html.includes('href="javascript:'), "javascript: 链接不得渲染为锚点");
  assert.match(html, /<a href="https:\/\/example\.com"/);
  assert.equal(safeUrl("javascript:alert(1)"), null);
  assert.equal(safeUrl("https://a.example"), "https://a.example");
  assert.equal(safeUrl("/rel/path"), "/rel/path");
  assert.equal(escapeHtml("<a>&"), "&lt;a&gt;&amp;");
});

test("列表与嵌套列表渲染为对应 DOM 结构", () => {
  const html = renderMarkdownToHtml(sampleMarkdown);
  assert.match(html, /<ul><li><p>第一项<\/p><\/li><li><p>第二项<\/p>/);
  assert.match(html, /<ul><li><p>嵌套项<\/p><\/li><\/ul>/);
  assert.match(html, /<ol><li><p>第三<\/p><\/li><li><p>第四<\/p><\/li><\/ol>/);
  assert.equal((html.match(/<li>/g) || []).length, 5);
  assert.match(html, /<blockquote><p>引用一行<\/p><\/blockquote>/);
  assert.match(html, /<hr>/);
  assert.match(html, /<img src="\/logo.png" alt="Logo"/);
});

test("行首被转义的 # 不渲染为标题", () => {
  const html = renderMarkdownToHtml("\\# 不是标题");
  assert.ok(!html.includes("<h1"));
  assert.match(html, /<p># 不是标题<\/p>/);
});

test("分析计数与渲染结构一致且重复渲染稳定（不加倍转义）", () => {
  const a = analyzeMarkdown(sampleMarkdown);
  assert.equal(a.headings, 2);
  assert.equal(a.tables, 1);
  assert.equal(a.codeBlocks, 1);
  assert.equal(a.listItems, 5);
  assert.equal(a.links, 2); // 普通链接 + 代码文本链接；代码块内链接不计

  const once = renderMarkdownToHtml(sampleMarkdown);
  const twice = renderMarkdownToHtml(sampleMarkdown);
  assert.equal(once, twice);
  assert.ok(!once.includes("&amp;amp;"));
  const escaped = renderMarkdownToHtml("A & B <C> D");
  assert.ok(escaped.includes("A &amp; B &lt;C&gt; D"));
  assert.ok(!escaped.includes("&amp;amp;"));
});

test("自适应反引号代码 span 可包含反引号", () => {
  const html = renderMarkdownToHtml("`` a`b ``");
  assert.match(html, /<code>a`b<\/code>/);
});
