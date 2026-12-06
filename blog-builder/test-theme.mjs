import assert from 'node:assert/strict'
import fs from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const [theme, upstream] = process.argv.slice(2)
if (!theme || !upstream) throw new Error('Usage: node test-theme.mjs THEME THEME_ROOT')
const scratch = await fs.mkdtemp(path.join(os.tmpdir(), 'dianhui-theme-check-'))
try {
  const input = path.join(scratch, 'input')
const output = '/out'
  await fs.mkdir(path.join(input, 'public', 'media'), { recursive: true })
  await fs.mkdir(output, { recursive: true })
  await fs.writeFile(path.join(input, 'public', 'media', 'test.txt'), 'linked asset')
  await fs.writeFile(path.join(input, 'blog.json'), JSON.stringify({
    Theme: theme, Title: 'Dianhui Blog Fixture', Description: 'Tenant introduction',
    Color: '#0052d9', Author: 'fixture-user', Origin: 'https://fixture-user.nbs.red:8443',
    Introduction: '# About the tenant\n\nProfile introduction',
    Posts: [{
      Slug: 'active-article', Title: 'Verified article', Summary: 'Portable excerpt',
      Tags: ['fixture'], Date: '2025-01-21', Body: '# Sample post\n\nArticle body verification marker.',
    }],
    Documents: [{ Title: 'Public guide', Path: '/my-guide/' }],
  }))
  const run = spawnSync(process.execPath, [fileURLToPath(new URL('./render.mjs', import.meta.url)), input, output, upstream],
    { stdio: 'inherit', env: { ...process.env, DIANHUI_SCRATCH: scratch } })
  assert.equal(run.status, 0)
  const home = await fs.readFile(path.join(output, 'index.html'), 'utf8')
  assert.match(home, /Dianhui Blog Fixture/)
  assert.match(home, /Verified article/)
  assert.match(home, /href="\/my-guide\/"/)
  assert.match(home, /_dianhui\/compat.css/)
  assert.equal(await fs.readFile(path.join(output, 'media', 'test.txt'), 'utf8'), 'linked asset')
  const html = await fs.readdir(output, { recursive: true })
  const articles = html.filter(file => file.endsWith('.html') && file.includes('active-article'))
  assert.ok(articles.length > 0)
  const post = await fs.readFile(path.join(output, articles[0]), 'utf8')
  assert.match(post, /Article body verification marker/)
  let outputBytes = 0
  for (const file of await fs.readdir(output, { recursive: true })) {
    const stat = await fs.stat(path.join(output, file))
    if (stat.isFile()) outputBytes += stat.size
  }
  console.log(theme + ' passed home, article, public document links and media (' + outputBytes + ' bytes)')
} finally {
  await fs.rm(scratch, { recursive: true, force: true })
}
