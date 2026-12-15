import en, { type Messages } from './en.ts'

/** Dev-only pseudo-language (`?lang=xx`): every message wrapped in ⟦…⟧. */
const wrap = (s: string) => `⟦${s}⟧`

function pseudo(value: unknown, key: string): unknown {
  if (key === 'fmt') return value
  if (typeof value === 'string') return wrap(value)
  if (typeof value === 'function') {
    return (...args: unknown[]) => {
      const out = (value as (...a: unknown[]) => unknown)(...args)
      return typeof out === 'string' ? wrap(out) : Array.isArray(out) ? out.map((p, i) => (i === 1 ? p : wrap(String(p)))) : out
    }
  }
  if (Array.isArray(value)) return value.map((v) => (typeof v === 'string' ? wrap(v) : v))
  if (value && typeof value === 'object') return Object.fromEntries(Object.entries(value).map(([k, v]) => [k, pseudo(v, k)]))
  return value
}

export default pseudo(en, '') as Messages
