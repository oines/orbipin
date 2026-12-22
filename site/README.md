# OrbiPin 静态站

中文入口为 `/`，英文入口为 `/en/`。网页、图片和公开示例全部同源，访客点击「复制给 Agent」时只写入剪贴板。下载、修改模板和渲染 PNG 由访客的 Agent 在本地完成。官网不收集用户输入，也无需运行 Node 服务。

## 本地预览

在仓库根目录使用 Node.js 20 或更新版本，无需 npm install。

```sh
node site/build.mjs
python3 -m http.server 8962 --bind 127.0.0.1 --directory site/dist
```

- `build.mjs` 生成两种语言的 HTML、搜索引擎索引和静态资源。复制指令中的绝对地址始终指向正式站点。
- `copy.mjs` 包含作品、操作示例和常见问题。新增作品时准备两种语言的 WebP、示例 JSON 和 SwiftUI 预览 PNG。构建时会检查页面及复制指令引用的文件。
- 原生示例图使用 OrbiPin iOS 组件和模拟数据。离线工具会近似绘制系统字体及符号，不保证与 SwiftUI 逐像素一致。
- `/privacy`、`/support` 和 `/skill.md` 由同域已有服务提供，单独运行本地静态服务器时不会提供这三个路由。

## 发布

在干净的工作树中生成网页，再用 Go、Bash 和 Python 3 构建 macOS、Linux、Windows 的 arm64 和 amd64 预览工具。构建物仅放入被 Git 忽略的 `dist/`，包括文件大小、SHA-256 清单和许可证。

```sh
node site/build.mjs
bash site/tools.sh "$PWD/site/dist/landing/tools"
```

将完整的 `site/dist/` 内容复制到服务器新的 `/srv/orbipin/site/releases/<版本>/` 目录，确保 Caddy 可读取但不可写。校验 `landing/tools/manifest.json` 中的下载文件后，通过以下方式切换版本。回退时指定上一个目录即可。

```sh
cd /srv/orbipin/site
ln -s "releases/$version" "next-$version"
mv -Tf "next-$version" current
```

[生产 Caddyfile](../deploy/Caddyfile) 只需首次安装或更改路由时更新。后续纯静态发布无需重启服务。检查两种语言的首页、示例图、预览工具和 TestFlight 链接，并运行 `python3 deploy/smoke.py` 验证原有服务。

通用线形图标来自 Lucide，见[许可证](assets/icons-license.txt)。Apple 标识来自 Simple Icons。产品名称和商标归各自权利人所有。
