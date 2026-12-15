import { ArrowDown, ArrowUp, Plus, Trash } from '@phosphor-icons/react'
import { useMemo } from 'react'
import type { RenderDiagnostic } from '../api'
import { useT } from '../i18n/i18n'
import AutoTextarea from '../ui/AutoTextarea'
import {
  addItem,
  moveItem,
  parseCv,
  pathKey,
  read,
  readText,
  removeItem,
  setScalar,
  setStringList,
  type Path,
} from './yamlEdit'

type FieldKind = 'text' | 'date' | 'long' | 'list'
/** A rendercv key, the key of its label in `t.form.fields` (when not the same), its kind. */
type FieldSpec = [key: string, kind?: FieldKind, label?: string]

const DATES: FieldSpec[] = [
  ['start_date', 'date'],
  ['end_date', 'date'],
  ['date', 'date', 'dateInstead'],
]
const BODY: FieldSpec[] = [
  ['summary', 'long'],
  ['highlights', 'list'],
]

// rendercv entry types, detected by their identifying key; `kind` names them in `t.form.kinds`.
// Templates are CV content, in English like rendercv's own sample.
const ENTRY_TYPES: { kind: string; key: string; fields: FieldSpec[]; template: Record<string, unknown> }[] = [
  {
    kind: 'Experience', key: 'company',
    fields: [['company'], ['position'], ['location'], ...DATES, ...BODY],
    template: { company: 'Company', position: 'Position', start_date: null, end_date: 'present', location: null, highlights: [] },
  },
  {
    kind: 'Education', key: 'institution',
    fields: [['institution'], ['area'], ['degree'], ['location'], ...DATES, ...BODY],
    template: { institution: 'Institution', area: 'Area', degree: null, start_date: null, end_date: null, highlights: [] },
  },
  {
    kind: 'Publication', key: 'authors',
    fields: [['title'], ['authors', 'list'], ['journal'], ['doi'], ['url'], ['date', 'date'], ['summary', 'long']],
    template: { title: 'Title', authors: ['Author'], journal: null, date: null },
  },
  {
    kind: 'Entry', key: 'name',
    fields: [['name'], ['location'], ...DATES, ...BODY],
    template: { name: 'Name', date: null, highlights: [] },
  },
  { kind: 'OneLine', key: 'label', fields: [['label'], ['details', 'long']], template: { label: 'Label', details: 'Details' } },
  { kind: 'Bullet', key: 'bullet', fields: [['bullet', 'long']], template: { bullet: 'Bullet point' } },
]

const typeOf = (entry: unknown) =>
  entry && typeof entry === 'object' && !Array.isArray(entry)
    ? ENTRY_TYPES.find((t) => t.key in (entry as object))
    : undefined

type Props = {
  text: string
  onChange: (text: string) => void
  diagnostics: RenderDiagnostic[]
}

export default function FormView({ text, onChange, diagnostics }: Props) {
  const t = useT()
  const doc = useMemo(() => parseCv(text), [text])
  const errors = useMemo(() => {
    const m = new Map<string, string[]>()
    for (const d of diagnostics) if (d.path) m.set(d.path, [...(m.get(d.path) ?? []), d.message])
    return m
  }, [diagnostics])

  if (!doc) {
    return <p className="alert form-msg">{t.form.syntaxError}</p>
  }

  const field = (path: Path, label: string, kind: FieldKind = 'text') => {
    const key = pathKey(path)
    const msgs = errors.get(key)
    const invalid = msgs ? true : undefined
    let control
    if (kind === 'list') {
      const raw = read(doc, path)
      const lines = Array.isArray(raw) ? raw.map((v) => String(v ?? '')) : []
      control = (
        <AutoTextarea
          aria-invalid={invalid}
          value={lines.join('\n')}
          onChange={(e) => onChange(setStringList(text, path, e.target.value.split('\n')))}
        />
      )
    } else if (kind === 'long') {
      control = (
        <AutoTextarea aria-invalid={invalid} value={readText(doc, path)} onChange={(e) => onChange(setScalar(text, path, e.target.value))} />
      )
    } else {
      control = (
        <input
          aria-invalid={invalid}
          value={readText(doc, path)}
          placeholder={kind === 'date' ? t.form.datePlaceholder : undefined}
          onChange={(e) => onChange(setScalar(text, path, e.target.value, { year: kind === 'date' }))}
        />
      )
    }
    return (
      <label key={key} className={`field field-${kind}${msgs ? ' invalid' : ''}`}>
        <span>{label}</span>
        {control}
        {msgs?.map((m) => (
          <small key={m}>{m}</small>
        ))}
      </label>
    )
  }

  const listControls = (listPath: Path, i: number, length: number) => (
    <span className="item-actions">
      <button type="button" className="ghost sm icon" title={t.form.moveUp} aria-label={t.form.moveUp} disabled={i === 0} onClick={() => onChange(moveItem(text, listPath, i, -1))}>
        <ArrowUp size={14} />
      </button>
      <button
        type="button"
        className="ghost sm icon"
        title={t.form.moveDown}
        aria-label={t.form.moveDown}
        disabled={i === length - 1}
        onClick={() => onChange(moveItem(text, listPath, i, 1))}
      >
        <ArrowDown size={14} />
      </button>
      <button type="button" className="ghost sm icon remove" title={t.form.remove} aria-label={t.form.remove} onClick={() => onChange(removeItem(text, listPath, i))}>
        <Trash size={14} />
      </button>
    </span>
  )

  const networksPath: Path = ['cv', 'social_networks']
  const networks = (read(doc, networksPath) as unknown[] | undefined) ?? []
  const sections = (read(doc, ['cv', 'sections']) as Record<string, unknown[]> | undefined) ?? {}

  return (
    <div className="form-view">
      <fieldset>
        <legend>{t.form.header}</legend>
        <div className="grid">
          {field(['cv', 'name'], t.form.fields.name)}
          {field(['cv', 'headline'], t.form.fields.headline)}
          {field(['cv', 'location'], t.form.fields.location)}
          {field(['cv', 'email'], t.form.fields.email)}
          {field(['cv', 'phone'], t.form.fields.phone)}
          {field(['cv', 'website'], t.form.fields.website)}
        </div>
      </fieldset>

      <fieldset>
        <legend>{t.form.socialNetworks}</legend>
        {/* Suggestions come from the CV itself; rendercv's diagnostic lists the accepted names. */}
        <datalist id="networks">
          {[...new Set(networks.map((_, i) => readText(doc, [...networksPath, i, 'network'])).filter(Boolean))].map((n) => (
            <option key={n} value={n} />
          ))}
        </datalist>
        {Array.isArray(networks) &&
          networks.map((_, i) => (
            <div key={i} className="row">
              <label className="field">
                <span>{t.form.network}</span>
                <input
                  list="networks"
                  value={readText(doc, [...networksPath, i, 'network'])}
                  onChange={(e) => onChange(setScalar(text, [...networksPath, i, 'network'], e.target.value))}
                />
              </label>
              {field([...networksPath, i, 'username'], t.form.fields.username)}
              {listControls(networksPath, i, networks.length)}
            </div>
          ))}
        <button type="button" className="sm add" onClick={() => onChange(addItem(text, networksPath, { network: 'GitHub', username: 'username' }))}>
          <Plus size={14} />
          {t.form.addNetwork}
        </button>
      </fieldset>

      {Object.entries(sections).map(([title, entries]) => {
        const sectionPath: Path = ['cv', 'sections', title]
        if (!Array.isArray(entries)) return null
        const sectionType = typeOf(entries[0])
        const kind = sectionType && t.form.kinds[sectionType.kind]
        const textSection = entries.length > 0 && entries.every((e) => typeof e === 'string')
        return (
          <fieldset key={title}>
            <legend>
              {title} <span className="muted">{textSection ? t.form.textKind : (kind?.[0] ?? '')}</span>
            </legend>
            {entries.map((entry, i) => {
              const entryPath = [...sectionPath, i]
              const type = typeOf(entry)
              return (
                <div key={i} className="entry">
                  <div className="entry-head">
                    <strong>
                      {typeof entry === 'string'
                        ? t.form.paragraph(i + 1)
                        : readText(doc, [...entryPath, type?.key ?? 'name']) || t.form.entry(i + 1)}
                    </strong>
                    {listControls(sectionPath, i, entries.length)}
                  </div>
                  {typeof entry === 'string' ? (
                    field(entryPath, t.form.fields.text, 'long')
                  ) : type ? (
                    <div className="grid">
                      {type.fields.map(([k, fieldKind, label]) => field([...entryPath, k], t.form.fields[label ?? k] ?? k, fieldKind))}
                    </div>
                  ) : (
                    <p className="muted">{t.form.yamlOnlyEntry}</p>
                  )}
                </div>
              )
            })}
            <button
              type="button"
              className="sm add"
              onClick={() => onChange(addItem(text, sectionPath, textSection ? 'New paragraph' : (sectionType?.template ?? { bullet: 'Bullet point' })))}
            >
              <Plus size={14} />
              {textSection ? t.form.addParagraph : (kind?.[1] ?? t.form.addEntry)}
            </button>
          </fieldset>
        )
      })}
      <p className="muted form-msg">{t.form.yamlOnlyHint}</p>
    </div>
  )
}
