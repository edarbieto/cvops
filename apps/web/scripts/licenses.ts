// Third-party licenses of the packages the web app ships to the browser.
//
// The production dependencies of package.json, followed through node_modules, become
// /third-party-licenses.json (emitted by the build, served by the dev server), which the
// About page lists with each license's full text. The build fails on a license outside
// ALLOWED or a package without a license file: that is the web app's license check in CI.
import { existsSync, readdirSync, readFileSync, realpathSync } from 'node:fs'
import { dirname, join } from 'node:path'
import type { Plugin } from 'vite'

export const FILE = 'third-party-licenses.json'

// Permissive licenses compatible with distributing the bundle under the AGPL.
const ALLOWED = new Set(['MIT', 'ISC', 'Apache-2.0', 'BSD-2-Clause', 'BSD-3-Clause', '0BSD', 'OFL-1.1'])

export type License = { name: string; version: string; license: string; url?: string; text: string }

type Manifest = {
  name: string
  version: string
  license?: string | { type: string }
  repository?: string | { url: string }
  homepage?: string
  dependencies?: Record<string, string>
  optionalDependencies?: Record<string, string>
}

const NOTICE = /^(licen[cs]e|copying|notice)(\.(md|txt))?$/i

// Licenses whose text names no copyright holder, so a package that omits the file still
// gets the exact text (the typst.ts WASM packages ship none).
const STANDARD = new URL('./license-texts/', import.meta.url)
const standardText = (license: string) => {
  const file = new URL(`${license}.txt`, STANDARD)
  return existsSync(file) ? readFileSync(file, 'utf8').trim() : ''
}

/** The folder of package `name` as Node would resolve it from `from`, or null. */
function find(name: string, from: string): string | null {
  for (let dir = from; ; dir = dirname(dir)) {
    const candidate = join(dir, 'node_modules', name)
    if (existsSync(join(candidate, 'package.json'))) return realpathSync(candidate)
    if (dirname(dir) === dir) return null
  }
}

function sourceUrl(pkg: Manifest): string | undefined {
  const repo = typeof pkg.repository === 'string' ? pkg.repository : pkg.repository?.url
  const url = repo?.replace(/^git\+/, '').replace(/\.git$/, '').replace(/^git:\/\//, 'https://')
  if (url?.startsWith('https://')) return url
  if (url?.startsWith('github:') || /^[\w.-]+\/[\w.-]+$/.test(url ?? '')) return `https://github.com/${url!.replace(/^github:/, '')}`
  return pkg.homepage
}

/** Every production dependency of the app at `root`, with its license text. */
export function collect(root: string): License[] {
  const app = JSON.parse(readFileSync(join(root, 'package.json'), 'utf8')) as Manifest
  const seen = new Map<string, License>()
  const problems: string[] = []

  const visit = (name: string, from: string, optional: boolean) => {
    const dir = find(name, from)
    if (!dir) {
      if (!optional) problems.push(`${name}: not installed`)
      return
    }
    const pkg = JSON.parse(readFileSync(join(dir, 'package.json'), 'utf8')) as Manifest
    const key = `${pkg.name}@${pkg.version}`
    if (seen.has(key)) return
    const license = typeof pkg.license === 'string' ? pkg.license : (pkg.license?.type ?? 'UNKNOWN')
    const notices = readdirSync(dir).filter((f) => NOTICE.test(f)).sort()
    const text = notices.map((f) => readFileSync(join(dir, f), 'utf8').trim()).join('\n\n') || standardText(license)
    if (!ALLOWED.has(license)) problems.push(`${key}: license ${license} is not allowed`)
    if (!text) problems.push(`${key}: no license file`)
    seen.set(key, { name: pkg.name, version: pkg.version, license, url: sourceUrl(pkg), text })
    for (const dep of Object.keys(pkg.dependencies ?? {})) visit(dep, dir, false)
    for (const dep of Object.keys(pkg.optionalDependencies ?? {})) visit(dep, dir, true)
  }
  for (const dep of Object.keys(app.dependencies ?? {})) visit(dep, root, false)

  if (problems.length) throw new Error(`third-party licenses:\n  ${problems.join('\n  ')}`)
  return [...seen.values()].sort((a, b) => a.name.localeCompare(b.name))
}

/** Emits /third-party-licenses.json in builds and serves it in development. */
export function thirdPartyLicenses(): Plugin {
  let root = process.cwd()
  return {
    name: 'cvops-third-party-licenses',
    configResolved(config) {
      root = config.root
    },
    configureServer(server) {
      server.middlewares.use(`/${FILE}`, (_req, res) => {
        res.setHeader('Content-Type', 'application/json')
        res.end(JSON.stringify(collect(root)))
      })
    },
    generateBundle() {
      this.emitFile({ type: 'asset', fileName: FILE, source: JSON.stringify(collect(root)) })
    },
  }
}
