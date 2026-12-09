<script setup>
import { NButton, NCard, NConfigProvider, NTag } from 'naive-ui'

const theme = {
  common: {
    primaryColor: '#3057c9',
    primaryColorHover: '#2549b2',
    primaryColorPressed: '#1b388f',
    primaryColorSuppl: '#3057c9',
    borderRadius: '10px',
    fontFamily: 'Inter, "PingFang SC", "Microsoft YaHei", sans-serif',
  },
}

const steps = [
  { title: '创建站点', label: '设置', detail: '填写标题、网址和主题色，工作台会生成可编辑的文档结构。' },
  { title: '编写内容', label: '编辑', detail: '用直观的 Markdown 编辑器编写内容，右侧管理页面、文件与站点属性，并实时预览。' },
  { title: '发布并分享', label: '发布', detail: '构建完成后复制公开链接。后续更新可以沿用同一个地址。' },
]
const blogThemes = ['Mizuki', 'Fuwari', 'AstroPaper', 'AnZhiYU', 'PaperMod']
</script>

<template>
  <n-config-provider :theme-overrides="theme">
    <header class="top">
      <div class="frame top-inner">
        <a href="/" class="brand" aria-label="点汇文档首页"><span class="mark" aria-hidden="true">点</span>点汇文档</a>
        <nav aria-label="主导航">
          <a href="#workflow">工作流程</a>
          <a href="#personal-blog">个人博客</a>
          <a href="#developer-tools">Git 与 AI</a>
          <a href="#database-hosting">数据库与托管</a>
          <a href="#knowledge">知识库</a>
          <a href="#downloads">客户端下载</a>
          <a href="#help">新手指南</a>
          <a href="#accounts">账户权益</a>
        </nav>
        <n-button tag="a" href="/app/" secondary type="primary" class="top-action">进入工作台 <span aria-hidden="true">↗</span></n-button>
      </div>
    </header>

    <main>
      <section class="hero">
        <div class="frame hero-grid">
          <div class="intro">
            <p class="eyebrow"><span></span> 文档站与个人博客工作台</p>
            <h1>从第一行文档<br />到<span>公开上线</span></h1>
            <p class="lead">从图形化编写器到完整静态网站代码编辑，再到云端发布，一处完成。无需准备服务器；文档、知识库、博客与静态网页共用一个工作台。</p>
            <div class="actions">
              <n-button tag="a" type="primary" size="large" href="/app/">开始编写 <span aria-hidden="true">↗</span></n-button>
              <n-button tag="a" size="large" href="#workflow">查看工作流程</n-button>
            </div>
            <p class="note">直接注册即可同时部署 3 个站点。</p>
          </div>

          <figure class="preview" aria-label="点汇文档编辑器预览示例">
            <div class="preview-bar">
              <span class="window-dots" aria-hidden="true"><i></i><i></i><i></i></span>
              <span>产品使用指南</span>
              <n-tag size="small" type="success" :bordered="false">已发布</n-tag>
            </div>
            <div class="preview-body">
              <aside class="preview-nav">
                <span class="preview-nav-title">文档页面</span>
                <span class="selected">快速开始</span>
                <span>功能说明</span>
                <span>常见问题</span>
              </aside>
              <div class="preview-content">
                <p class="preview-kicker">使用指南 / 快速开始</p>
                <p class="preview-title">快速开始</p>
                <p class="preview-copy">创建第一个站点，整理页面，再发布为可分享的文档链接。</p>
                <div class="preview-tip"><b>提示</b><br />发布后，读者可直接通过链接访问。</div>
              </div>
            </div>
            <figcaption class="preview-foot"><span>编辑预览示例</span><span>VitePress</span></figcaption>
          </figure>
        </div>
      </section>

      <section id="workflow" class="frame section">
        <p class="eyebrow"><span></span> 工作流程</p>
        <h2>创建、编写、发布</h2>
        <div class="cards">
          <n-card v-for="step in steps" :key="step.title" class="info-card" :bordered="false">
            <p class="card-label">{{ step.label }}</p>
            <h3>{{ step.title }}</h3>
            <p>{{ step.detail }}</p>
          </n-card>
        </div>
      </section>

      <section id="personal-blog" class="blog-section">
        <div class="frame section blog-layout">
          <div>
            <p class="eyebrow"><span></span> 个人博客</p>
            <h2>给自己的文章一个独立首页</h2>
            <p class="lead">编辑个人介绍和文章，填写摘要、日期与标签。发布后，读者从你的子域名根路径进入博客，也能找到你公开的文档站。</p>
            <n-button tag="a" type="primary" size="large" href="/app/" class="bottom-action">在工作台创建博客 <span aria-hidden="true">↗</span></n-button>
          </div>
          <n-card class="info-card" :bordered="false">
            <h3>博客主题</h3>
            <div class="theme-list">
              <n-tag v-for="theme in blogThemes" :key="theme" :bordered="false" type="info">{{ theme }}</n-tag>
            </div>
            <p>每个账户最多发布一个个人博客。</p>
          </n-card>
        </div>
      </section>

      <section id="developer-tools" class="frame section">
        <p class="eyebrow"><span></span> 开发者工具</p>
        <h2>源码、编辑与发布连接在一起</h2>
        <div class="cards">
          <n-card class="info-card" :bordered="false">
            <p class="card-label">Git over HTTPS</p>
            <h3>本地编辑，云端同步</h3>
            <p>为每个项目单独配置读写权限，使用 Git 克隆、拉取和推送 Markdown 源文件。</p>
          </n-card>
          <n-card class="info-card" :bordered="false">
            <p class="card-label">MCP / AI</p>
            <h3>让 AI 协助维护内容</h3>
            <p>连接支持 MCP 的客户端，创建草稿、修改页面并将内容提交到安全构建队列。</p>
          </n-card>
          <n-card class="info-card" :bordered="false">
            <p class="card-label">账户保护</p>
            <h3>配额与源码安全检查</h3>
            <p>账户设置提供存储用量、站内通知和安全保证书；源码推送会检查文件大小、类型与风险特征。</p>
          </n-card>
        </div>
      </section>

      <section id="database-hosting" class="blog-section">
        <div class="frame section">
          <p class="eyebrow"><span></span> 数据与静态托管</p>
          <h2>把数据连接到应用与个人网站</h2>
          <p class="lead">可视化编辑静态网站源文件，直接在线开发和预览；会员还可启用受限 PHP 运行，复杂 PHP 环境可联系客服评估。</p>
          <div class="cards">
            <n-card class="info-card" :bordered="false">
              <p class="card-label">MySQL 协议</p>
              <h3>会员可远程连接自有数据库</h3>
              <p>每个数据库单独生成与撤销凭据，使用 TLS 连接 dianhui.linjade.com:3307；账户只能访问已授权的数据。支持常用单表查询与数据增删改，不支持建表、关联查询和事务。</p>
            </n-card>
            <n-card class="info-card" :bordered="false">
              <p class="card-label">博客数据嵌入</p>
              <h3>共享表更新后自动刷新</h3>
              <p>在博客编辑器插入已公开的数据表，访客加载页面时读取最新记录。嵌入只读，不会修改数据库。</p>
            </n-card>
            <n-card class="info-card" :bordered="false">
              <p class="card-label">静态网页托管</p>
              <h3>在线编辑或上传站点</h3>
              <p>在代码工作区管理 HTML、CSS、JavaScript、图片与多级文件，即时保存并预览；也可以上传 ZIP。站点源码不对访客开放。</p>
            </n-card>
            <n-card class="info-card" :bordered="false">
              <p class="card-label">会员 PHP</p>
              <h3>在静态站中运行受限 PHP</h3>
              <p>会员可为站点开启隔离执行的受限 PHP，禁用高风险函数并限制内存、时间与请求大小。完整 PHP 环境请联系客服。</p>
            </n-card>
          </div>
          <n-button tag="a" type="primary" size="large" href="/app/" class="bottom-action">进入工作台配置数据库与静态托管 <span aria-hidden="true">↗</span></n-button>
        </div>
      </section>

      <section id="knowledge" class="blog-section">
        <div class="frame section">
          <p class="eyebrow"><span></span> 团队知识库</p>
          <h2>用 XLog 把团队经验整理成知识花园</h2>
          <div class="cards">
            <n-card class="info-card" :bordered="false"><h3>链接式知识网络</h3><p>知识库由 Go 语言 XLog 生成，支持标签、知识条目关系与只读静态发布，适合团队手册、FAQ 与流程说明。</p></n-card>
            <n-card class="info-card" :bordered="false"><h3>协作工作区</h3><p>个人项目与团队项目统一管理，可邀请成员并设置查看、编辑、发布和管理权限。</p></n-card>
            <n-card class="info-card" :bordered="false"><h3>传统 VitePress 首页</h3><p>文档站可配置 hero 标题、介绍与按钮，也可以关闭传统首页，直接进入文档内容。</p></n-card>
          </div>
          <n-button tag="a" type="primary" size="large" href="/app/" class="bottom-action">创建团队知识库 <span aria-hidden="true">↗</span></n-button>
        </div>
      </section>

      <section class="frame section">
        <p class="eyebrow"><span></span> 专业版工作台</p>
        <h2>为常用项目打造专属界面</h2>
        <div class="cards">
          <n-card class="info-card" :bordered="false"><h3>主题配色与背景</h3><p>有效会员可以设置工作台强调色、HTTPS 背景图和界面透明度，塑造适合自己的专业工作区。</p></n-card>
          <n-card class="info-card" :bordered="false"><h3>自定义常用文案</h3><p>调整工作台名称、欢迎语和侧栏标题；普通账户继续使用简洁默认界面。</p></n-card>
          <n-card class="info-card" :bordered="false"><h3>会员能力按需启用</h3><p>受限 PHP、专业工作台与现有会员权益在账户有效期内开放，完整运行环境可联系客服。</p></n-card>
        </div>
        <n-button tag="a" type="primary" size="large" href="/app/" class="bottom-action">进入工作台探索最新功能 <span aria-hidden="true">↗</span></n-button>
      </section>

      <section id="downloads" class="frame section">
        <p class="eyebrow"><span></span> 多端使用</p>
        <h2>浏览器、桌面与移动端</h2>
        <p class="lead">网页版会根据屏幕自动调整编辑布局；Android 安装包可直接下载，Windows 版本正在适配。</p>
        <div class="cards download-cards">
          <n-card class="info-card" :bordered="false"><p class="card-label">Windows x64</p><h3>客户端适配中</h3><p>Windows 桌面版本正在准备；完成适配后会在此提供安装包。</p><n-button disabled>即将推出</n-button></n-card>
          <n-card class="info-card" :bordered="false"><p class="card-label">Android</p><h3>APK 安装包</h3><p>下载签名安装包，安装后登录点汇文档账户即可使用。</p><n-button tag="a" type="primary" href="/downloads/dianhui-android.apk" download>下载 Android APK</n-button></n-card>
          <n-card class="info-card planned" :bordered="false"><p class="card-label">未来计划适配</p><h3>macOS 与 iOS</h3><p>这两个平台暂未提供安装包。</p><n-button disabled>敬请期待</n-button></n-card>
        </div>
      </section>

      <section id="help" class="account-section">
        <div class="frame section">
          <p class="eyebrow"><span></span> 新手指南与使用文档</p>
          <h2>第一次使用，从一个小站点开始</h2>
          <div class="cards">
            <n-card class="info-card" :bordered="false"><h3>1. 创建项目</h3><p>选择文档站、个人博客或知识库，再设置标题和站点地址。</p></n-card>
            <n-card class="info-card" :bordered="false"><h3>2. 编写页面</h3><p>在编辑器输入内容，使用工具栏排版；右侧文件与属性面板管理页面和站点介绍。</p></n-card>
            <n-card class="info-card" :bordered="false"><h3>3. 保存并发布</h3><p>草稿自动保存。发布前检查预览，之后可从历史版本恢复草稿。</p></n-card>
          </div>
          <p class="help-note">团队协作：创建团队工作区 → 邀请成员邮箱 → 对项目授予所需角色。Git 与 MCP 凭据可在个人中心按项目单独配置。</p>
        </div>
      </section>

      <section id="accounts" class="account-section">
        <div class="frame section">
          <p class="eyebrow"><span></span> 账户权益</p>
          <h2>按站点数量选择注册方式</h2>
          <div class="cards account-cards">
            <n-card class="info-card" :bordered="false">
              <h3>直接注册</h3>
              <p class="quota">同时部署 <strong>3</strong> 个站点</p>
              <p>下线一个站点后，可将名额用于其他文档。</p>
            </n-card>
            <n-card class="info-card" :bordered="false">
              <h3>邀请码注册</h3>
              <p class="quota"><strong>不限</strong> 部署站点数</p>
            <p>会员可使用专属工作台、PHP 和现有会员权益。</p>
            </n-card>
          </div>
          <n-button tag="a" type="primary" size="large" href="/app/" class="bottom-action">进入云端工作台 <span aria-hidden="true">↗</span></n-button>
        </div>
      </section>
    </main>

    <footer class="frame footer"><a href="/" class="brand"><span class="mark" aria-hidden="true">点</span>点汇文档</a><a href="/app/">云端工作台 ↗</a></footer>
  </n-config-provider>
</template>
