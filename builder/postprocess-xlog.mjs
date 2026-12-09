import { readdir, readFile, writeFile } from 'node:fs/promises'
import { join, extname } from 'node:path'

const [root, slug] = process.argv.slice(2)
if (!root || !/^[a-z][a-z0-9-]{0,38}[a-z0-9]$/.test(slug || '')) {
  throw new Error('invalid XLog output path')
}
const prefix = `/${slug}/`

async function visit(dir) {
  for (const item of await readdir(dir, { withFileTypes: true })) {
    const path = join(dir, item.name)
    if (item.isDirectory()) {
      await visit(path)
      continue
    }
    if (!['.html', '.css', '.xml', '.json'].includes(extname(item.name))) continue
    const text = await readFile(path, 'utf8')
    const baseAware = text
      .replace(/((?:href|src|action|content|hx-[a-z-]+)=["'])\/(?!\/)/gi, `$1${prefix}`)
      .replace(/url\((["']?)\/(?!\/)/gi, `url($1${prefix}`)
    if (baseAware !== text) await writeFile(path, baseAware)
  }
}

await visit(root)
