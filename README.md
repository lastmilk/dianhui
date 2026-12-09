# 点汇文档

点汇文档由 Flutter/TDesign 工作台、Go/PostgreSQL API、隔离的静态构建器和 Vue 3/Naive UI 官网组成。用户可在浏览器中编辑 Markdown、管理文档站和个人博客，并将静态站点发布到公网。

## 构建

- Go 1.26 或更新版本。在仓库根目录运行 `go test ./...` 和 `go build .`。
- Flutter 稳定版 SDK。在 `client` 目录运行 `flutter pub get`、`flutter analyze` 和 `flutter build web --release --base-href /app/ --no-web-resources-cdn`。应用标识为 `red.nbs.dianhui`。Windows x64 便携包和已签名 Android APK 由 `.github/workflows/release-clients.yml` 构建并附加到 GitHub Release。Android 首次发布前，按 `client/README-release.md` 创建签名密钥并在 GitHub Actions 配置四项仓库密钥。
- Linux 主机上运行 `docker build -t dianhui-builder builder` 与 `docker build -t dianhui-php-sandbox static-php`。第一个镜像包含固定版本的 VitePress 与 Go XLog 构建工具；构建容器运行时断网。第二个镜像仅在会员启用受限 PHP 时使用，PHP 容器也断网、只读挂载用户站点并受 CPU、内存、进程数和执行时间限制。发布进程需要能够使用 Docker。应配置仅供此服务使用的 rootless Docker 和专用系统账户，避免授予面板管理员权限。

## 运行与域名

1. 创建专用 PostgreSQL 数据库和角色，设置 `DATABASE_URL`。应用首次启动创建小规模邀请内测使用的状态表。单个服务实例运行发布队列。
2. 从仓库根目录运行 `./dianhui`。默认监听 `127.0.0.1:8080`，读取 `client/build/web`，产物保存至 `data/releases`。宝塔启动时可通过 `DIANHUI_WEB`、`DIANHUI_DATA` 和 `DIANHUI_LISTEN` 配置绝对路径和监听地址。
3. 用 `./dianhui invite user@example.com` 创建 48 小时有效的单次邀请。将邀请码私下交给对应用户。
4. 在 DNS 控制台设置泛域名流量记录前，核对已有记录与宝塔站点。独立 ACME 客户端完成 DNS-01 签发后，将证书路径加入 `deploy/nginx.conf`，把配置合并到 Nginx 并运行 `nginx -t`，通过后再重载。首次测试使用 Let’s Encrypt staging，通过后发起正式签发。挑战 TXT 值由每次签发单独生成。
5. 验收时用邀请注册、创建文档并发布，验证首页、子页、旧版保留、下线和错误路径。通过本机 `curl http://localhost:8080/health` 查看发布队列、数据库和存储状态。将 `sh deploy/check-certificate.sh` 接入每日巡检，向运维接收人转发 30 天和 14 天阈值的到期告警。

部署包中的 `dianhui-linux-amd64` 安装为 `/opt/dianhui/dianhui`，前端目录为 `/opt/dianhui/web`。如使用 `deploy/dianhui.service`，将数据库连接、`DOCKER_HOST`、`DIANHUI_WEB=/opt/dianhui/web` 和 `DIANHUI_DATA=/var/lib/dianhui/data` 写入仅 root 可读的 `/etc/dianhui/service.env`，将数据目录交给专用账户 `dianhui`。

当前宝塔部署的管理域名是 `dianhui.linjade.com`。该主机的 443 端口由现有 Xray 服务使用，点汇使用 HTTPS 8443，Web 客户端复制的文档链接也采用该端口。官网位于 `/`，Flutter 工作台位于 `/app/`，共用 `/api/`。Nginx 的 80 端口接收证书续期请求，并将普通访问重定向至点汇的 HTTPS 入口。

官网源码在 `site`。运行 `npm ci` 和 `npm run build` 后，将 `dist` 部署到 `/opt/dianhui/site/dist`。工作台使用 `flutter build web --release --base-href /app/ --no-web-resources-cdn` 构建。

### 验证码与短信配置

验证码与短信参数由 Go 服务环境变量提供，**不要写入 Git、Flutter 配置、前端构建产物或日志**。留空时维持邮箱/密码注册；任一极验参数出现后，登录、注册和短信发送均要求完整极验配置和服务端二次校验。短信参数配置完整后，新注册用户必须通过阿里云短信验证码验证手机号。

| 环境变量 | 说明 |
| --- | --- |
| `GEETEST_CAPTCHA_ID` | 极验行为验证 4.0 captchaId，可下发给客户端 |
| `GEETEST_CAPTCHA_KEY` | 极验服务端密钥，仅 Go 服务读取 |
| `ALIYUN_ACCESS_KEY_ID` | RAM 用户 AccessKey ID |
| `ALIYUN_ACCESS_KEY_SECRET` | RAM 用户 AccessKey Secret，仅 Go 服务读取 |
| `ALIYUN_DYPNS_SIGN_NAME` | 号码认证服务短信签名 |
| `ALIYUN_DYPNS_TEMPLATE_CODE` | 已审核的短信模板 Code；模板参数需使用 `##code##` |
| `ALIYUN_DYPNS_TEMPLATE_PARAM` | 默认 `{"code":"##code##"}` |
| `ALIYUN_DYPNS_SCHEME_NAME` | 可选，与发送和核验接口使用同一方案名 |
| `ALIYUN_DYPNS_REGION` | 可选，默认 `cn-hangzhou` |
| `ALIYUN_DYPNS_ENDPOINT` | 可选，默认 `dypnsapi.aliyuncs.com` |

接入使用 GeeTest CAPTCHA v4 `/validate` 服务端复核，以及阿里云 Dypnsapi `SendSmsVerifyCode` 和 `CheckSmsVerifyCode` Go SDK；短信接口仅接受中国大陆手机号，并在服务端限制同一号码每分钟发送一次。配置完成后，先在极验/阿里云控制台核对来源域名、签名、模板和 RAM 权限，再进行联调。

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

## 远程数据库与静态网页托管

有效会员可在数据库页面生成独立的远程访问凭据，连接地址为 `dianhui.linjade.com:3307`，必须使用 TLS。每次轮换会立即撤销该数据库的旧凭据；连接身份仅能访问该账户授权的单个点汇数据库。网关使用 MySQL wire protocol，但当前只实现 `SHOW DATABASES/TABLES`、`DESCRIBE`、单表 `SELECT`（投影、简单 `AND` 比较、排序和 `LIMIT`）、带列清单的 `INSERT`，以及必须含 `WHERE` 的 `UPDATE`/`DELETE`。不支持 DDL、JOIN、子查询、多语句或事务；这是受限远程数据接口，不是完整 MySQL 服务。服务端不将 SQL 转发给 PostgreSQL，而是解析后在点汇表数据层执行。

工作台的“静态托管”支持在线编辑代码、目录文件管理、自动保存和预览，也允许上传 ZIP；站点入口为 `https://username.nbs.red/_sites/<站点标识>/`。根目录必须有 `index.html`；ZIP 上传限制为 32 MiB，解压后限制为 128 MiB、最多 4,000 个文件。在线编辑单文件最多 1 MiB，站点文件仍经过路径、文件类型、配额与危险特征检查；每账户静态托管站点最多 10 个。源码包默认私有。有效会员可开启受限 PHP：仅允许 `.php` 文件在独立无网络、只读站点挂载的 PHP 容器内执行，并限制请求/响应大小、执行时间、内存、CPU、进程数和调用频率，同时禁用进程、网络与高风险函数；PHP 只可读站点目录和固定运行时文件，不能访问服务器其他路径。完整 PHP 环境需联系客服开通。

如需启用 MySQL 网关，服务环境应设置 `DIANHUI_MYSQL_LISTEN=0.0.0.0:3307`、`DIANHUI_MYSQL_TLS_CERT` 和 `DIANHUI_MYSQL_TLS_KEY`，证书私钥需仅授予服务账户读取权限；公网防火墙也必须开放 TCP 3307。证书轮换时应同步更新网关证书并重启服务。

## Git、MCP 与安全策略

- 每个项目通过 `https://dianhui.linjade.com:8443/git/<username>/<slug>.git` 提供标准 Git over HTTPS。首次访问会从当前草稿初始化 `main` 分支。源码格式为 `dianhui.json` 和 `pages/*.md`；推送更新云端草稿，之后由用户在工作台或 MCP 工具中发起发布。
- 个人中心可以为项目分配 Git 读写权限，密码只在创建或轮换时显示一次。旧账户若未设置专用凭据，暂时兼容邮箱前缀与账户密码的完整访问方式；创建或撤销专用账户后，该兼容方式关闭。用户首次登录会收到安全提醒。
- `/mcp` 实现 MCP Streamable HTTP `2025-11-25`，个人中心可创建或撤销 Bearer 令牌。工具允许创建项目、读取和更新 Markdown 草稿、进入受限发布队列；不会执行 AI 提交的 shell 命令或构建脚本。
- 单账户默认总存储上限为 250 MiB，可通过 `DIANHUI_ACCOUNT_QUOTA_MIB` 调整（允许 16–4096 MiB）；单项目草稿 20 MiB、Git 推送 64 MiB、Git 仓库源文件 50 MiB、最多 4,000 个文件。发布构建另受既有容器内存、时间和产物大小限制。
- Git 推送只接受 `dianhui.json`、`README.md` 与 `pages/*.md`，拒绝脚本/HTML、自定义主题、符号链接和子模块。遇到恶意内容特征时会拒绝推送、生成站内警告并临时下线关联站点。签署站内安全保证书后可在无发布冻结的情况下恢复；30 天内累计 3 次警告会下线该账户全部网站并冻结发布 7 天。
- 建议生产环境为 Go 服务配置专用系统账户、只读系统文件和独立数据目录；MCP 与 Git 凭据以加盐 PBKDF2 摘要保存在服务端状态库，访问密钥不会明文落库。

文档编辑器提供格式工具栏、Markdown 源码与实时预览、右侧页面文件列表和站点属性。格式工具支持常用强调、标题、引用、代码、链接、图片、表格和列表。历史版本最多保留 30 个且不超过 90 天；自动保存快照按分钟合并，可手动保存版本，恢复前可预览并且只恢复草稿，不会直接上线。静态托管的在线代码编辑器带多语言语法高亮，改动立即写入草稿并可预览。

## 知识库与团队协作

文档站可在属性面板中启用或关闭传统 VitePress 首页，并设置首页 Hero 标题、介绍、简介与按钮。关闭后直接以文档内容作为首页。知识库使用 Go 开源项目 XLog 生成只读静态知识花园，支持分类、标签、页面关系、搜索和订阅资源；构建器会自动为 `/知识库地址/` 子路径修正 XLog 的根路径引用。上游采用 MIT 许可证：[XLog](https://github.com/emad-elsaid/xlog)。知识条目的摘要、分类和标签由编辑器维护，Git 与 MCP 也可协作。

有效会员可以在个人中心定制工作台主题颜色、HTTPS 背景图、界面透明度、工作台名称、欢迎语和侧栏标题。免费账户仍使用默认工作台界面；会员状态由服务端校验，设置只保存在当前账户下。

每个账户有个人工作区；团队可创建共享工作区、通过绑定邮箱的一次性邀请加入，并为项目授予查看者、编辑者、发布者或管理员权限。团队项目与文件计入工作区所有者的存储配额。项目权限与工作区成员权限共同生效，MCP 和 Git 写入也执行同一套权限检查。

官网 `/` 提供平台介绍、知识库与协作说明、网页版使用指南和客户端下载入口。`/app/` 是响应式 Flutter 工作台；GitHub Release 的 Windows 和 Android 下载链接在第一次成功发布客户端版本后可用。macOS 与 iOS 暂列为未来计划。
