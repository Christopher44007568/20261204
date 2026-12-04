// 两份演示文档，各自引用不同域名/类型的远程资源。

export const DOCUMENTS = [
  {
    id: "doc-alpha",
    title: "文档 A：产品介绍",
    html: `
      <h2>产品介绍</h2>
      <p>下面的远程图片默认会被阻断，只显示来源域名。</p>
      <img src="https://img.example.com/hero.png" alt="hero" width="160" height="90">
      <p>字体与背景同样受控：</p>
      <link rel="preload" as="font" href="https://fonts.example.org/display.woff2">
      <div style="width:220px;height:80px;background-image:url('https://cdn.example.net/backdrop.jpg');">
        背景区域
      </div>
      <style>
        @font-face {
          font-family: DisplayFont;
          src: url(https://fonts.example.org/display.woff2);
        }
        .banner {
          background: url(https://cdn.example.net/banner.png) center/cover;
          height: 60px;
        }
      </style>
      <div class="banner">横幅</div>
    `,
  },
  {
    id: "doc-beta",
    title: "文档 B：团队页面",
    html: `
      <h2>团队页面</h2>
      <img src="https://photos.example.org/team-1.jpg" width="120" height="80">
      <img src="https://photos.example.org/team-2.jpg" width="120" height="80">
      <div style="background-image: url(https://static.example.net/pattern.gif); height: 50px;">
        图案背景
      </div>
      <link rel="icon" href="https://icons.example.com/favicon.ico">
    `,
  },
];
