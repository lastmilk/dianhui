import fs from 'node:fs/promises'
import path from 'node:path'
import { createHash } from 'node:crypto'
import { parse, parseFragment, serialize } from 'parse5'
import { base, escapeHTML, generate, prepare, put } from './adapters.mjs'

const [input, output, themeRoot = '/opt/theme'] = process.argv.slice(2)
if (!input || !output) throw new Error('Usage: render.mjs INPUT OUTPUT [THEME_ROOT]')
const blog = JSON.parse(await fs.readFile(path.join(input, 'blog.json'), 'utf8'))
if (process.env.DIANHUI_THEME && process.env.DIANHUI_THEME !== blog.Theme)
  throw new Error('Theme does not match this image')
const allowed = new URL(blog.Origin)
if (allowed.protocol !== 'https:' || !allowed.hostname.endsWith('.nbs.red') ||
  allowed.username || allowed.password || allowed.pathname !== '/' || allowed.search || allowed.hash)
  throw new Error('Invalid blog origin')
const work = path.join(process.env.DIANHUI_SCRATCH || '/tmp', 'dianhui-theme')
await fs.mkdir(work, { recursive: true })
await fs.cp(themeRoot, work, {
  recursive: true,
  filter: name => !['.git', 'node_modules', 'dist', '.astro', 'db.json', '.github'].includes(path.basename(name)),
})
const dependencies = path.join(themeRoot, 'node_modules')
try {
  await fs.mkdir(path.join(work, 'node_modules'), { recursive: true })
  for (const dependency of await fs.readdir(dependencies)) {
    if (dependency === '.vite' || dependency === '.vite-temp') continue
    const actual = await fs.realpath(path.join(dependencies, dependency))
    if ((await fs.stat(actual)).isDirectory()) {
      await fs.symlink(actual, path.join(work, 'node_modules', dependency),
        process.platform === 'win32' ? 'junction' : 'dir')
    }
  }
} catch (err) {
  if (err.code !== 'ENOENT' || blog.Theme !== 'papermod') throw err
}
if (blog.Theme === 'mizuki') {
  await fs.rm(path.join(work, 'public', 'pio'), { recursive: true, force: true })
}
const result = await prepare(work, blog)
await generate(work, blog.Theme)
const generated = path.join(work, result)
await fs.mkdir(output, { recursive: true })
await fs.cp(generated, output, { recursive: true })
try {
  await fs.cp(path.join(input, 'public', 'media'), path.join(output, 'media'), { recursive: true })
} catch (err) {
  if (err.code !== 'ENOENT') throw err
}

const themePaths = { papermod: 'themes/PaperMod', anzhiyu: 'themes/anzhiyu' }
const upstream = path.join(themeRoot, themePaths[blog.Theme] || '')
const themes = JSON.parse(await fs.readFile(new URL('./themes.json', import.meta.url), 'utf8'))
const origin = themes[blog.Theme]
for (const file of ['LICENSE', 'LICENSE.MIT']) {
  try { await put(output, '_dianhui/' + file, await fs.readFile(path.join(upstream, file))) }
  catch (err) { if (err.code !== 'ENOENT') throw err }
}
await put(output, '_dianhui/source.json', JSON.stringify(origin, null, 2))
await put(output, '_dianhui/compat.css', [
  ':root{--dianhui-accent:' + blog.Color + ';--font-google-sans-code:ui-monospace,monospace}',
  '.dianhui-profile{box-sizing:border-box;max-width:980px;margin:2rem auto;padding:1.2rem 1.5rem;width:calc(100% - 2rem);border:1px solid color-mix(in srgb,currentColor 18%,transparent);border-radius:12px;line-height:1.6}',
  '.dianhui-profile h2{font-size:1.1rem;margin:.2rem 0 .8rem}',
  '.dianhui-profile a{color:var(--dianhui-accent);text-decoration:underline;text-underline-offset:3px}',
  '.dianhui-profile ul{margin:.5rem 0 1rem;padding-left:1.2rem}',
  '.dianhui-profile small{display:block;opacity:.78;margin-top:.7rem}',
  '.dianhui-banner{box-sizing:border-box;max-width:1200px;margin:1rem auto;padding:0 1rem}.dianhui-banner img{display:block;width:100%;max-height:420px;object-fit:cover;border-radius:16px}',
].join('\n'))

const files = []
async function collect(dir) {
  for (const entry of await fs.readdir(dir, { withFileTypes: true })) {
    const file = path.join(dir, entry.name)
    if (entry.isDirectory()) await collect(file)
    else if (entry.isFile() && entry.name.endsWith('.html')) files.push(file)
  }
}
await collect(output)
if (!files.some(file => path.relative(output, file) === 'index.html')) throw new Error('Generated blog homepage missing')
const htmlURL = value => {
  if (value === base || value === base.slice(0, -1)) return '/'
  if (!value.startsWith('/') || value.startsWith('//') || value.startsWith(base)) return value
  return value === '/' ? '/' : base + value.slice(1)
}
const external = value => /^(?:https?:)?\/\//i.test(value) &&
  !value.startsWith(blog.Origin + '/')
const addNodes = (target, markup) => {
  const fragment = parseFragment(markup)
  for (const n of fragment.childNodes) { n.parentNode = target; target.childNodes.push(n) }
}
const scriptAssets = new Map()
let hasDatabaseEmbeds = false

for (const file of files) {
  let html = await fs.readFile(file, 'utf8')
  let fileHasDatabaseEmbeds = false
  html = html.replace(/\{\{dianhui-data:([a-z][a-z0-9-]{0,38}[a-z0-9])\/([A-Za-z0-9_-]{4,64})\}\}/g,
    (_, database, table) => {
      fileHasDatabaseEmbeds = true
      hasDatabaseEmbeds = true
      return '<div class="dianhui-database-embed" data-database="' + database + '" data-table="' + table + '"><p>正在加载数据…</p></div>'
    })
  const doc = parse(html)
  const home = path.relative(output, file) === 'index.html'
  let head, body
  const traverse = node => {
    if (node.tagName === 'head') head = node
    if (node.tagName === 'body') body = node
    if (node.childNodes) node.childNodes = node.childNodes.filter(child => {
      const attrs = Object.fromEntries(child.attrs?.map(attr => [attr.name, attr.value]) || [])
      if (child.tagName === 'script' && attrs.src && external(attrs.src)) return false
      if (child.tagName === 'link' && attrs.href && external(attrs.href) && attrs.rel !== 'canonical') return false
      if (['iframe', 'object', 'embed', 'base'].includes(child.tagName)) return false
      traverse(child)
      return true
    })
    if (!node.attrs) return
    node.attrs = node.attrs.filter(attr => !attr.name.startsWith('on'))
    const attrs = Object.fromEntries(node.attrs.map(attr => [attr.name, attr.value]))
    for (const attr of node.attrs) {
      if (['href', 'src', 'poster', 'action'].includes(attr.name)) {
        if (/^\s*(?:javascript|vbscript):/i.test(attr.value)) attr.value = '#'
        if (node.tagName === 'link' && attrs.rel === 'canonical' && home) attr.value = blog.Origin + '/'
        else if (attr.value.startsWith(blog.Origin + '/')) attr.value = blog.Origin + htmlURL(attr.value.slice(blog.Origin.length))
        else attr.value = htmlURL(attr.value)
      } else if (attr.name === 'srcset') {
        attr.value = attr.value.split(',').map(part => {
          const [url, ...suffix] = part.trim().split(/\s+/)
          return [htmlURL(url), ...suffix].join(' ')
        }).join(', ')
      }
    }
    if (node.tagName === 'script' && !attrs.src &&
      (!attrs.type || ['module', 'text/javascript', 'application/javascript'].includes(attrs.type))) {
      const source = node.childNodes.map(child => child.value || '').join('')
      if (!source.trim()) return
      const id = createHash('sha256').update(source).digest('hex').slice(0, 24)
      scriptAssets.set(id, source)
      node.attrs.push({ name: 'src', value: base + '_dianhui/scripts/' + id + '.js' })
      node.childNodes = []
    }
  }
  traverse(doc)
  if (head) addNodes(head, '<link rel="stylesheet" href="' + base + '_dianhui/compat.css">')
  if (body) {
    const links = blog.Documents.map(document =>
      '<li><a data-no-swup href="' + document.Path + '">' + escapeHTML(document.Title) + '</a></li>').join('')
    const credit = '基于 <a href="' + origin.url.replace(/\.git$/, '') + '/tree/' + origin.rev +
      '">' + blog.Theme + '</a> · <a href="' + base + '_dianhui/LICENSE">主题许可证</a>'
    if (typeof blog.Banner === 'string' && /^https:\/\//i.test(blog.Banner)) {
      addNodes(body, '<figure class="dianhui-banner"><img src="' + escapeHTML(blog.Banner) + '" alt="' + escapeHTML(blog.Title) + ' 首图" loading="eager"></figure>')
      const banner = body.childNodes.pop()
      body.childNodes.unshift(banner)
      banner.parentNode = body
    }
    addNodes(body, '<aside class="dianhui-profile" aria-label="点汇文档"><a data-no-swup href="/">博客首页</a>' +
      (home && links ? '<h2>公开文档</h2><ul>' + links + '</ul>' : '') +
      '<small>' + credit + '</small></aside>')
    if (fileHasDatabaseEmbeds) addNodes(body, '<script defer src="' + base + '_dianhui/database-embed.js"></script>')
  }
  await fs.writeFile(file, serialize(doc))
}
for (const [id, source] of scriptAssets) await put(output, '_dianhui/scripts/' + id + '.js', source)
if (hasDatabaseEmbeds) {
  await put(output, '_dianhui/database-embed.js', `
(() => {
  const render = async () => {
    for (const host of document.querySelectorAll('.dianhui-database-embed:not([data-loaded])')) {
      host.dataset.loaded = '1';
      try {
        const db = host.dataset.database;
        const table = host.dataset.table;
        const response = await fetch('/_dianhui/data/' + encodeURIComponent(db) + '/' + encodeURIComponent(table) + '.json', { credentials: 'omit' });
        if (!response.ok) throw new Error('unavailable');
        const data = await response.json();
        const grid = document.createElement('div');
        grid.style.overflowX = 'auto';
        const tableElement = document.createElement('table');
        const head = document.createElement('thead');
        const header = document.createElement('tr');
        for (const field of data.Fields || []) { const cell = document.createElement('th'); cell.textContent = field.Name; header.append(cell); }
        head.append(header); tableElement.append(head);
        const body = document.createElement('tbody');
        for (const record of data.Records || []) {
          const row = document.createElement('tr');
          for (const field of data.Fields || []) { const cell = document.createElement('td'); cell.textContent = (record.Values || {})[field.ID] || ''; row.append(cell); }
          body.append(row);
        }
        tableElement.append(body); grid.append(tableElement); host.replaceChildren(grid);
        host.setAttribute('aria-label', data.Database + ' · ' + data.Table);
      } catch (_) { host.textContent = '数据暂时无法读取'; }
    }
  };
  render();
  new MutationObserver(render).observe(document.documentElement, { childList: true, subtree: true });
})();
`)
}
