import { execFileSync } from 'node:child_process'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { mkdirSync, readFileSync, rmSync } from 'node:fs'

const themes = JSON.parse(readFileSync(new URL('./themes.json', import.meta.url)))
const key = process.env.DIANHUI_THEME
const theme = themes[key]
if (!theme) throw new Error('Unknown theme')
const root = process.env.DIANHUI_THEME_ROOT || '/opt/theme'
const project = path.dirname(fileURLToPath(import.meta.url))
const upstream = key === 'anzhiyu' ? root + '/themes/anzhiyu'
  : key === 'papermod' ? root + '/themes/PaperMod' : root
const run = (cmd, args, cwd = root) =>
  execFileSync(cmd, args, { cwd, stdio: 'inherit' })
mkdirSync(upstream, { recursive: true })
run('git', ['init', '--quiet'], upstream)
run('git', ['fetch', '--quiet', '--depth=1', theme.url, theme.rev], upstream)
run('git', ['checkout', '--quiet', 'FETCH_HEAD'], upstream)
rmSync(upstream + '/.git', { recursive: true })

if (theme.pnpm) {
  run('npm', ['exec', '--yes', '--package=pnpm@' + theme.pnpm, '--', 'pnpm',
    'install', '--frozen-lockfile', '--ignore-scripts'], root)
} else if (key === 'anzhiyu') {
  run('cp', [path.join(project, 'hexo/package.json'), path.join(project, 'hexo/package-lock.json'), root])
  run('npm', ['ci', '--ignore-scripts', '--no-audit'], root)
} else {
  run('sh', ['-ec', [
    'cd /tmp',
    'base="https://github.com/gohugoio/hugo/releases/download/v0.158.0"',
    'curl -fsSLO "$base/hugo_0.158.0_linux-amd64.tar.gz"',
    'curl -fsSLO "$base/hugo_0.158.0_checksums.txt"',
    'grep " hugo_0.158.0_linux-amd64.tar.gz$" hugo_0.158.0_checksums.txt | sha256sum -c -',
    'mkdir -p "' + root + '/tools"',
    'tar -xzf hugo_0.158.0_linux-amd64.tar.gz -C "' + root + '/tools" hugo',
    'chmod 0755 "' + root + '/tools/hugo"',
    'rm hugo_0.158.0_linux-amd64.tar.gz hugo_0.158.0_checksums.txt',
  ].join('\n')], root)
}
