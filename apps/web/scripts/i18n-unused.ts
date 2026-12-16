// Fails when a message in the English catalogue is not used anywhere in src/ (ADR-012).
// A message `t.group.key` counts as used when `group.key` appears in the code. Groups read
// with a computed key (`t.errors[code]`) are listed in DYNAMIC and checked as a whole.
// Node runs this file directly: it strips the types.
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import en from '../src/i18n/en.ts'

const SRC = new URL('../src/', import.meta.url).pathname
const DYNAMIC = [
  'fmt',
  'errors',
  'form.fields',
  'form.kinds',
  'applications.statuses',
  'exportMenu.formats',
  'site.features',
  'legal.privacy',
  'legal.terms',
  'legal.consent',
  'account.linkErrors',
  'editor.status',
  'editor.severity',
  'login.signup_not_allowed',
  'login.email_unverified',
  'login.email_in_use',
  'login.login_failed',
  'viewer.notFound',
  'viewer.unavailable',
  'viewer.loadFailed',
  'editorPhrases',
]

const CATALOGUES = ['en.ts', 'es.ts', 'pseudo.ts']

function leaves(node: unknown, path: string[] = []): string[] {
  const key = path.join('.')
  if (DYNAMIC.includes(key)) return []
  if (node && typeof node === 'object' && !Array.isArray(node)) {
    return Object.entries(node).flatMap(([k, v]) => leaves(v, [...path, k]))
  }
  return [key]
}

function sources(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const p = join(dir, e.name)
    if (e.isDirectory()) return sources(p)
    // The catalogues define the messages; they do not use them.
    return /\.tsx?$/.test(e.name) && !CATALOGUES.includes(e.name) ? [p] : []
  })
}

const code = sources(SRC)
  .map((f) => readFileSync(f, 'utf8'))
  .join('\n')
const unused = leaves(en).filter((key) => !new RegExp(`\\b${key.replace(/\./g, '\\.')}\\b`).test(code))

if (unused.length > 0) {
  console.error(`Unused messages in src/i18n/en.ts (remove them, or list the group in DYNAMIC):`)
  for (const key of unused) console.error(`  ${key}`)
  process.exit(1)
}
console.log(`i18n: all ${leaves(en).length} messages are used.`)
