# 点汇文档

点汇文档由 Flutter/TDesign 工作台、Go/PostgreSQL API、隔离的静态构建器和 Vue 3/Naive UI 官网组成。用户可在浏览器中编辑 Markdown、管理文档站和个人博客，并将静态站点发布到公网。

## 构建

- Go 1.26 或更新版本。在仓库根目录运行 `go test ./...` 和 `go build .`。
- Flutter 稳定版 SDK。在 `client` 目录运行 `flutter pub get`、`flutter analyze` 和 `flutter build web --release --no-web-resources-cdn`。Android 和 iOS 宿主工程已包含，应用标识为 `red.nbs.dianhui`。使用 Android SDK 构建 APK，在 macOS 上使用 Xcode 签名并构建 iOS。
- Linux 主机上运行 `docker build -t dianhui-builder builder`。构建器运行时断网，发布进程需要能够使用 Docker。应配置仅供此服务使用的 rootless Docker 和专用系统账户，避免授予面板管理员权限。

## 运行与域名

1. 创建专用 PostgreSQL 数据库和角色，设置 `DATABASE_URL`。应用首次启动创建小规模邀请内测使用的状态表。单个服务实例运行发布队列。
2. 从仓库根目录运行 `./dianhui`。默认监听 `127.0.0.1:8080`，读取 `client/build/web`，产物保存至 `data/releases`。宝塔启动时可通过 `DIANHUI_WEB`、`DIANHUI_DATA` 和 `DIANHUI_LISTEN` 配置绝对路径和监听地址。
3. 用 `./dianhui invite user@example.com` 创建 48 小时有效的单次邀请。将邀请码私下交给对应用户。
4. 在 DNS 控制台设置泛域名流量记录前，核对已有记录与宝塔站点。独立 ACME 客户端完成 DNS-01 签发后，将证书路径加入 `deploy/nginx.conf`，把配置合并到 Nginx 并运行 `nginx -t`，通过后再重载。首次测试使用 Let’s Encrypt staging，通过后发起正式签发。挑战 TXT 值由每次签发单独生成。
5. 验收时用邀请注册、创建文档并发布，验证首页、子页、旧版保留、下线和错误路径。通过本机 `curl http://localhost:8080/health` 查看发布队列、数据库和存储状态。将 `sh deploy/check-certificate.sh` 接入每日巡检，向运维接收人转发 30 天和 14 天阈值的到期告警。

部署包中的 `dianhui-linux-amd64` 安装为 `/opt/dianhui/dianhui`，前端目录为 `/opt/dianhui/web`。如使用 `deploy/dianhui.service`，将数据库连接、`DOCKER_HOST`、`DIANHUI_WEB=/opt/dianhui/web` 和 `DIANHUI_DATA=/var/lib/dianhui/data` 写入仅 root 可读的 `/etc/dianhui/service.env`，将数据目录交给专用账户 `dianhui`。

当前宝塔部署的管理域名是 `dianhui.linjade.com`。该主机的 443 端口由现有 Xray 服务使用，点汇使用 HTTPS 8443，Web 客户端复制的文档链接也采用该端口。官网位于 `/`，Flutter 工作台位于 `/app/`，共用 `/api/`。Nginx 的 80 端口接收证书续期请求，并将普通访问重定向至点汇的 HTTPS 入口。

官网源码在 `site`。运行 `npm ci` 和 `npm run build` 后，将 `dist` 部署到 `/opt/dianhui/site/dist`。工作台使用 `flutter build web --release --base-href /app/ --no-web-resources-cdn` 构建。

直接注册的账户最多同时部署 3 个站点，并可保留最多 5 个站点项目。邀请注册的账户和原有邀请用户享有不限数量的站点。下线站点或首次构建失败会释放发布名额。单站大小和并发构建限额按既有配置执行。

## 个人博客

每个账户最多创建并发布一个个人博客。博客占用一个站点发布名额，使用 `https://username.nbs.red:8443/` 根路径；文档站保留在各自的子路径。普通注册账户最多同时发布 3 个站点，邀请码注册账户不设站点数量上限。博客和文档共享发布队列、存储配额、回滚及下线机制。

博客由隔离的静态构建器生成，不开放自定义命令、主题配置代码、服务器端脚本或用户提供的 HTML 注入入口。容器禁用网络、以只读文件系统和非特权身份运行，限制内存、CPU、进程数、构建时间和输出体积。发布前会对主题 HTML 做安全清理，保留同账户已公开文档的链接。主题构建镜像在服务部署前生成，运行时不访问 GitHub 或包仓库。

`blog-builder/themes.json` 固定五款主题的 GitHub 仓库、提交哈希、上游许可证和构建工具版本。部署时一次构建轻量的 `dianhui-blog-builder` 运行镜像，锁定版本的主题源码和依赖存放在 `/opt/dianhui/blog-themes/<主题>`，作为只读目录挂载给断网的运行容器。安装/更新主题依赖使用临时 `node:24-bookworm-slim` 容器，主题安装脚本固定提交版本并关闭 npm 生命周期脚本。运行镜像和五份主题文件共享单机磁盘，不为每款主题复制整套容器依赖层：

```sh
docker build -t dianhui-blog-builder blog-builder
```

本机适配检查可使用 `node blog-builder/test-theme.mjs THEME THEME_ROOT`，其中 `THEME_ROOT` 是该主题源码及其 `node_modules` 目录。AnZhiYU 和 PaperMod 还需要其 Hexo 7.3 或 Hugo 0.158 构建工具。部署账户需要能够使用运行镜像，并保持构建器网络隔离。博客子域名 HTTPS 使用 `*.nbs.red` 泛域名证书；本机部署现状为 8443 端口，DNS 与 Nginx 路由应沿用既有证书和子域名入口。

上游项目及许可证： [Mizuki（Apache-2.0/MIT）](https://github.com/LyraVoid/Mizuki)、[Fuwari（MIT）](https://github.com/saicaca/fuwari)、[AstroPaper（MIT）](https://github.com/satnaing/astro-paper)、[AnZhiYU（GPL-3.0）](https://github.com/anzhiyu-c/hexo-theme-anzhiyu)、[PaperMod（MIT）](https://github.com/adityatelange/hugo-PaperMod)。公开博客附带上游提交及许可证文件。

Flutter 工作台使用 `tdesign_flutter` 组件和移动/桌面自适应布局。博客可配置名称、简介、主题配色及文章标题、摘要、日期和标签；页面正文可直接用 Markdown 编辑并实时预览。

## Git、MCP 与安全策略

- 每个项目通过 `https://dianhui.linjade.com:8443/git/<username>/<slug>.git` 提供标准 Git over HTTPS。首次访问会从当前草稿初始化 `main` 分支。源码格式为 `dianhui.json` 和 `pages/*.md`；推送更新云端草稿，之后由用户在工作台或 MCP 工具中发起发布。
- 个人中心可以为项目分配 Git 读写权限，密码只在创建或轮换时显示一次。旧账户若未设置专用凭据，暂时兼容邮箱前缀与账户密码的完整访问方式；创建或撤销专用账户后，该兼容方式关闭。用户首次登录会收到安全提醒。
- `/mcp` 实现 MCP Streamable HTTP `2025-11-25`，个人中心可创建或撤销 Bearer 令牌。工具允许创建项目、读取和更新 Markdown 草稿、进入受限发布队列；不会执行 AI 提交的 shell 命令或构建脚本。
- 单账户默认总存储上限为 250 MiB，可通过 `DIANHUI_ACCOUNT_QUOTA_MIB` 调整（允许 16–4096 MiB）；单项目草稿 20 MiB、Git 推送 64 MiB、Git 仓库源文件 50 MiB、最多 4,000 个文件。发布构建另受既有容器内存、时间和产物大小限制。
- Git 推送只接受 `dianhui.json`、`README.md` 与 `pages/*.md`，拒绝脚本/HTML、自定义主题、符号链接和子模块。遇到恶意内容特征时会拒绝推送、生成站内警告并临时下线关联站点。签署站内安全保证书后可在无发布冻结的情况下恢复；30 天内累计 3 次警告会下线该账户全部网站并冻结发布 7 天。
- 建议生产环境为 Go 服务配置专用系统账户、只读系统文件和独立数据目录；MCP 与 Git 凭据以加盐 PBKDF2 摘要保存在服务端状态库，访问密钥不会明文落库。

编辑器以 Markdown 源码和实时预览为主视图，右侧提供页面文件列表与站点标题、简介、首图地址、主题色等属性。图片上传支持 PNG、JPEG 和 WebP，由服务端解码并重新编码为 PNG。
