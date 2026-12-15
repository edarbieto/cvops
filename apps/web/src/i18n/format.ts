/**
 * Plurals, numbers, dates and language names for one interface language (ADR-012).
 * Each catalogue builds its own, so messages and formats always agree on the language.
 */
export type PluralForms = { other: string } & Partial<Record<Intl.LDMLPluralRule, string>>

const STEPS: [Intl.RelativeTimeFormatUnit, number][] = [
  ['second', 60],
  ['minute', 60],
  ['hour', 24],
  ['day', 7],
  ['week', 4.35],
  ['month', 12],
  ['year', Infinity],
]

export function formats(lang: string) {
  const rules = new Intl.PluralRules(lang)
  const numbers = new Intl.NumberFormat(lang)
  const relative = new Intl.RelativeTimeFormat(lang, { numeric: 'auto' })
  const absolute = new Intl.DateTimeFormat(lang, { dateStyle: 'medium', timeStyle: 'short' })
  const names = new Intl.DisplayNames([lang], { type: 'language' })
  return {
    lang,
    /** The form for `n` (falling back to `other`), with `#` as the formatted number. */
    plural: (n: number, forms: PluralForms) => (forms[rules.select(n)] ?? forms.other).replaceAll('#', numbers.format(n)),
    number: (n: number) => numbers.format(n),
    /** "2 hours ago", "yesterday", "3 weeks ago"; past a year, the date. */
    timeAgo(iso: string, now = Date.now()): string {
      let value = (new Date(iso).getTime() - now) / 1000
      for (const [unit, size] of STEPS) {
        if (Math.abs(value) < size) return relative.format(Math.round(value), unit)
        value /= size
      }
      return absolute.format(new Date(iso))
    },
    /** Full date and time, e.g. for a tooltip next to timeAgo. */
    dateTime: (iso: string) => absolute.format(new Date(iso)),
    /** A language's name in this language, capitalized as a label: `fr` → "Francés". */
    language(code: string): string {
      const name = names.of(code) ?? code
      return name.charAt(0).toLocaleUpperCase(lang) + name.slice(1)
    },
  }
}

export type Formats = ReturnType<typeof formats>
