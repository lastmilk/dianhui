import fs from 'node:fs/promises'
import path from 'node:path'
import { spawnSync } from 'node:child_process'

export const base = '/_blog/'
const json = value => JSON.stringify(value)
const escapeHTML = value => String(value).replace(/[&<>"']/g, char =>
  ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[char])
const put = async (root, file, data) => {
  const target = path.join(root, file)
  await fs.mkdir(path.dirname(target), { recursive: true })
  await fs.writeFile(target, data)
}
const read = (root, file) => fs.readFile(path.join(root, file), 'utf8')
const remove = (root, file) => fs.rm(path.join(root, file), { recursive: true, force: true })
const metadata = post => ({
  title: escapeHTML(post.Title), description: escapeHTML(post.Summary),
  tags: post.Tags.map(escapeHTML), draft: false,
})
const yaml = (frontmatter, body) => '---\n' +
  Object.entries(frontmatter).map(([key, value]) =>
    key + ': ' + (['published', 'pubDatetime', 'date'].includes(key) ? value : json(value))).join('\n') +
  '\n---\n\n' + body + '\n'
const safeName = value => /^[a-z][a-z0-9-]{0,39}$/.test(value)
const actions = { fuwari: prepareFuwari, mizuki: prepareMizuki, astropaper: prepareAstroPaper,
  anzhiyu: prepareHexo, papermod: prepareHugo }

export async function prepare(work, blog) {
  if (!Object.hasOwn(actions, blog.Theme)) throw new Error('Unknown theme')
  if (!/^#[0-9a-f]{6}$/i.test(blog.Color)) throw new Error('Invalid theme color')
  for (const post of blog.Posts) {
    if (!safeName(post.Slug) || !/^\d{4}-\d{2}-\d{2}$/.test(post.Date))
      throw new Error('Invalid article identifier or date')
  }
  return actions[blog.Theme](work, blog)
}

async function replacePosts(work, blog, additional) {
  await remove(work, 'src/content/posts')
  await fs.mkdir(path.join(work, 'src/content/posts'), { recursive: true })
  for (const post of blog.Posts) {
    await put(work, 'src/content/posts/' + post.Slug + '.md', yaml({
      ...metadata(post), ...additional(post),
    }, post.Body))
  }
}

async function astroConfig(work, config, blog, settings = {}) {
  const extension = path.extname(config)
  const backup = 'dianhui-upstream' + extension
  await fs.rename(path.join(work, config), path.join(work, backup))
  const { vite, ...astroSettings } = settings
  await put(work, config,
    'import upstream from "./' + backup + '";\n' +
    'const config = { ...upstream, ...' + json({ site: blog.Origin, base, outDir: './dist', ...astroSettings }) + ' };\n' +
    (vite ? 'config.vite = { ...upstream.vite, ...' + json(vite) +
      ', optimizeDeps: { ...upstream.vite?.optimizeDeps, ...' + json(vite.optimizeDeps || {}) +
      ' }, server: { ...upstream.vite?.server, ...' + json(vite.server || {}) + ' } };\n' : '') +
    'export default config;\n')
}

async function prepareFuwari(work, blog) {
  const original = await read(work, 'src/config.ts')
  await put(work, 'src/config.ts', original + '\n' +
    'Object.assign(siteConfig,' + json({ title: blog.Title, subtitle: blog.Description, lang: 'zh_CN' }) + ');\n' +
    'Object.assign(siteConfig.themeColor,' + json({ hue: hue(blog.Color), fixed: true }) + ');\n' +
    'Object.assign(profileConfig,' + json({ name: blog.Author, bio: blog.Description, links: [] }) + ');\n' +
    'navBarConfig.links = [LinkPreset.Home, LinkPreset.Archive, LinkPreset.About];\n' +
    'licenseConfig.enable = false;\n')
  await replacePosts(work, blog, post => ({ published: post.Date }))
  await put(work, 'src/content/spec/about.md', blog.Introduction)
  await astroConfig(work, 'astro.config.mjs', blog)
  return 'dist'
}

async function prepareMizuki(work, blog) {
  await fs.copyFile(path.join(work, 'src/assets/images/avatar.webp'), path.join(work, 'public/avatar.webp'))
  await remove(work, 'src/pages/og')
  for (const asset of ['public/assets/music', 'public/images/albums', 'public/images/demos'])
    await remove(work, asset)
  const siteConfigPath = 'src/config/siteConfig.ts'
  let themeConfig = await read(work, siteConfigPath)
  themeConfig = themeConfig
    .replace(/desktop:\s*\[[\s\S]*?\]\s*,\s*\/\/ 桌面横幅图片/, 'desktop: ["/avatar.webp"], // 桌面横幅图片')
    .replace(/mobile:\s*\[[\s\S]*?\]\s*,\s*\/\/ 移动横幅图片/, 'mobile: ["/avatar.webp"], // 移动横幅图片')
    .replace(/carousel:\s*\{\s*enable:\s*true,/, 'carousel: { enable: false,')
  await put(work, siteConfigPath, themeConfig)
  const upstreamConfig = await read(work, 'astro.config.mjs')
  await put(work, 'astro.config.mjs', upstreamConfig
    .replace(/^import \{ (?:rehypeMermaid|rehypePlantuml|remarkMermaid|remarkPlantuml) \} from .*;\r?\n/gm, '')
    .replace(/^\s*remarkMermaid,\r?\n/gm, '')
    .replace(/^\s*\[remarkPlantuml, markdownConfig\.plantuml\],\r?\n/gm, '')
    .replace(/^\s*rehypeMermaid,\r?\n/gm, '')
    .replace(/^\s*rehypePlantuml,\r?\n/gm, ''))
  const overrides = {
    siteConfig: {
      title: blog.Title, subtitle: blog.Description, siteURL: blog.Origin + '/',
      lang: 'zh_CN', navbarTitle: { text: blog.Title }, font: { mode: 'system' },
      themeColor: { hue: hue(blog.Color), fixed: true },
      banner: {
        src: { desktop: ['/avatar.webp'], mobile: ['/avatar.webp'] },
        carousel: { enable: false, interval: 6, switchable: false },
      },
      featurePages: Object.fromEntries(['anime', 'diary', 'friends', 'projects',
        'skills', 'timeline', 'albums', 'devices', 'aiTools'].map(key => [key, false])),
    },
    navBarConfig: { links: [
      { name: '首页', url: '/' }, { name: '归档', url: '/archive/' }, { name: '关于', url: '/about/' },
    ] },
    profileConfig: { name: blog.Author, bio: blog.Description, avatar: '/avatar.webp', links: [] },
    licenseConfig: { enable: false },
    commentConfig: { enable: false },
    fullscreenWallpaperConfig: { enable: false },
    musicPlayerConfig: { enable: false },
    pioConfig: { enable: false },
  }
  for (const [key, value] of Object.entries(overrides))
    await put(work, 'src/config/overrides/' + key + '.ts', 'export default ' + json(value) + '\n')
  for (const route of ['ai-tools', 'albums', 'anime', 'devices', 'diary', 'friends', 'projects', 'skills', 'timeline']) {
    await remove(work, 'src/pages/' + route)
    await remove(work, 'src/pages/' + route + '.astro')
  }
  await replacePosts(work, blog, post => ({ published: post.Date, author: blog.Author, comment: false }))
  await put(work, 'src/content/spec/about.md', blog.Introduction)
  await astroConfig(work, 'astro.config.mjs', blog, {
    fonts: [],
    vite: { optimizeDeps: { noDiscovery: true, include: [] }, server: { warmup: { clientFiles: [] } } },
  })
  return 'dist'
}

async function prepareAstroPaper(work, blog) {
  const layout = await read(work, 'src/layouts/Layout.astro')
  await put(work, 'src/layouts/Layout.astro', layout
    .replace(/<Font\b[\s\S]*?\/>/g, '')
    .replace(/^import \{ ClientRouter \} from "astro:transitions";\r?\n/m, '')
    .replace(/^\s*<ClientRouter\s*\/>\r?\n/gm, ''))
  await remove(work, 'src/pages/og.png.ts')
  await put(work, 'astro-paper.config.ts', 'export default ' + json({
    site: { title: blog.Title, description: blog.Description, url: blog.Origin + '/',
      author: blog.Author, lang: 'zh-CN', timezone: 'Asia/Shanghai', profile: blog.Origin },
    features: { dynamicOgImage: false, editPost: { enabled: false } },
    socials: [], shareLinks: [],
  }) + '\n')
  await replacePosts(work, blog, post => ({ pubDatetime: post.Date + 'T12:00:00+08:00' }))
  await remove(work, 'src/content/pages')
  await put(work, 'src/content/pages/about.md', yaml({ title: '关于我' }, blog.Introduction))
  await astroConfig(work, 'astro.config.ts', blog, {
    fonts: [],
    i18n: { locales: ['zh-CN'], defaultLocale: 'zh-CN', routing: { prefixDefaultLocale: false } },
  })
  return 'dist'
}

async function prepareHexo(work, blog) {
  const manifest = JSON.parse(await read(work, 'package.json'))
  await put(work, 'package.json', json({ ...manifest, hexo: { version: '7.3.0' } }))
  await put(work, '_config.yml', json({
    title: blog.Title, description: blog.Description, author: blog.Author, language: 'zh-CN',
    timezone: 'Asia/Shanghai', url: blog.Origin + base, root: base,
    permalink: 'posts/:title/', theme: 'anzhiyu', source_dir: 'source', public_dir: 'public',
    index_generator: { path: '', per_page: 8, order_by: '-date' },
    highlight: { enable: true, line_number: true },
    marked: { prependRoot: false, postAsset: false },
  }))
  await put(work, '_config.anzhiyu.yml', json({
    menu: { '首页': '/', '归档': '/archives/', '关于': '/about/' },
    index_img: false, default_top_img: false, post_copyright: { enable: false },
    comments: { use: null }, local_search: { enable: false },
    algolia_search: { enable: false }, docsearch: { enable: false },
    busuanzi: { site_uv: false, site_pv: false, page_pv: false },
    CDN: { internal_provider: 'local', third_party_provider: 'unpkg' },
  }))
  await put(work, 'source/about/index.md', yaml({ title: '关于我' }, blog.Introduction))
  await remove(work, 'source/_posts')
  for (const post of blog.Posts)
    await put(work, 'source/_posts/' + post.Slug + '.md', yaml({
      ...metadata(post), date: post.Date + ' 12:00:00', comments: false,
    }, post.Body))
  return 'public'
}

async function prepareHugo(work, blog) {
  await put(work, 'hugo.json', json({
    baseURL: blog.Origin + base, title: blog.Title, theme: 'PaperMod', languageCode: 'zh-cn',
    defaultContentLanguage: 'zh', params: {
      author: blog.Author, description: blog.Description,
      homeInfoParams: { Title: blog.Title, Content: blog.Description },
      showReadingTime: true, showToc: true, showPostNavLinks: true,
    }, markup: { goldmark: { renderer: { unsafe: true } } },
    menus: { main: [{ identifier: 'about', name: '关于我', pageRef: '/about', weight: 10 },
      { identifier: 'archives', name: '归档', pageRef: '/archives', weight: 20 }] },
  }))
  await put(work, 'content/about.md', yaml({ title: '关于我' }, blog.Introduction))
  await put(work, 'content/archives.md', yaml({ title: '归档', layout: 'archives' }, ''))
  for (const post of blog.Posts)
    await put(work, 'content/posts/' + post.Slug + '.md', yaml({
      ...metadata(post), date: post.Date + 'T12:00:00+08:00',
    }, post.Body))
  return 'public'
}

function hue(hex) {
  const [r, g, b] = [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16) / 255)
  const max = Math.max(r, g, b), min = Math.min(r, g, b)
  const d = max - min
  if (!d) return 0
  return Math.round((60 * (max === r ? (g - b) / d : max === g ? (b - r) / d + 2 : (r - g) / d + 4) + 360) % 360)
}

export async function generate(work, theme) {
  if (theme === 'papermod') {
    return run(process.env.DIANHUI_HUGO || 'hugo', ['--minify', '--environment', 'production'], work, theme)
  }
  const cli = theme === 'anzhiyu' ? 'hexo' : 'astro'
  const root = path.join(work, 'node_modules', cli)
  const { bin } = jsonParse(await fs.readFile(path.join(root, 'package.json')))
  await run(process.execPath, [path.join(root, typeof bin === 'string' ? bin : bin[cli]),
    theme === 'anzhiyu' ? 'generate' : 'build'], work, theme)
}

function jsonParse(bytes) { return JSON.parse(bytes.toString()) }
function run(command, args, cwd, theme) {
  const result = spawnSync(command, args, {
    cwd, stdio: 'inherit', env: {
      ...process.env, ASTRO_TELEMETRY_DISABLED: '1', TZ: 'Asia/Shanghai', RAYON_NUM_THREADS: '2', GOMAXPROCS: '2',
      NODE_OPTIONS: process.env.NODE_OPTIONS || (theme === 'mizuki'
        ? '--max-old-space-size=256' : '--max-old-space-size=512'),
    },
  })
  if (result.status !== 0) throw result.error ?? new Error('Static generator returned ' + result.status)
}

export { put, escapeHTML }
