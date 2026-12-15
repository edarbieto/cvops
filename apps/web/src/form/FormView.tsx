import { ArrowDown, ArrowUp, Plus, Trash } from '@phosphor-icons/react'
import { useMemo } from 'react'
import type { RenderDiagnostic } from '../api'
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
type FieldSpec = [key: string, label: string, kind?: FieldKind]

const DATES: FieldSpec[] = [
  ['start_date', 'Start', 'date'],
  ['end_date', 'End', 'date'],
  ['date', 'Date (instead of start/end)', 'date'],
]
const BODY: FieldSpec[] = [
  ['summary', 'Summary', 'long'],
  ['highlights', 'Highlights (one per line)', 'list'],
]

// rendercv entry types, detected by their identifying key.
const ENTRY_TYPES: { kind: string; key: string; fields: FieldSpec[]; template: Record<string, unknown> }[] = [
  {
    kind: 'Experience', key: 'company',
    fields: [['company', 'Company'], ['position', 'Position'], ['location', 'Location'], ...DATES, ...BODY],
    template: { company: 'Company', position: 'Position', start_date: null, end_date: 'present', location: null, highlights: [] },
  },
  {
    kind: 'Education', key: 'institution',
    fields: [['institution', 'Institution'], ['area', 'Area'], ['degree', 'Degree'], ['location', 'Location'], ...DATES, ...BODY],
    template: { institution: 'Institution', area: 'Area', degree: null, start_date: null, end_date: null, highlights: [] },
  },
  {
    kind: 'Publication', key: 'authors',
    fields: [['title', 'Title'], ['authors', 'Authors (one per line)', 'list'], ['journal', 'Journal'], ['doi', 'DOI'], ['url', 'URL'], ['date', 'Date', 'date'], ['summary', 'Summary', 'long']],
    template: { title: 'Title', authors: ['Author'], journal: null, date: null },
  },
  {
    kind: 'Entry', key: 'name',
    fields: [['name', 'Name'], ['location', 'Location'], ...DATES, ...BODY],
    template: { name: 'Name', date: null, highlights: [] },
  },
  { kind: 'One line', key: 'label', fields: [['label', 'Label'], ['details', 'Details', 'long']], template: { label: 'Label', details: 'Details' } },
  { kind: 'Bullet', key: 'bullet', fields: [['bullet', 'Bullet', 'long']], template: { bullet: 'Bullet point' } },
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
  const doc = useMemo(() => parseCv(text), [text])
  const errors = useMemo(() => {
    const m = new Map<string, string[]>()
    for (const d of diagnostics) if (d.path) m.set(d.path, [...(m.get(d.path) ?? []), d.message])
    return m
  }, [diagnostics])

  if (!doc) {
    return <p className="alert form-msg">The YAML has a syntax error. Fix it in the YAML tab to use the form.</p>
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
          placeholder={kind === 'date' ? 'YYYY-MM, YYYY or present' : undefined}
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
      <button type="button" className="ghost sm icon" title="Move up" aria-label="Move up" disabled={i === 0} onClick={() => onChange(moveItem(text, listPath, i, -1))}>
        <ArrowUp size={14} />
      </button>
      <button
        type="button"
        className="ghost sm icon"
        title="Move down"
        aria-label="Move down"
        disabled={i === length - 1}
        onClick={() => onChange(moveItem(text, listPath, i, 1))}
      >
        <ArrowDown size={14} />
      </button>
      <button type="button" className="ghost sm icon remove" title="Remove" aria-label="Remove" onClick={() => onChange(removeItem(text, listPath, i))}>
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
        <legend>Header</legend>
        <div className="grid">
          {field(['cv', 'name'], 'Name')}
          {field(['cv', 'headline'], 'Headline')}
          {field(['cv', 'location'], 'Location')}
          {field(['cv', 'email'], 'Email')}
          {field(['cv', 'phone'], 'Phone')}
          {field(['cv', 'website'], 'Website')}
        </div>
      </fieldset>

      <fieldset>
        <legend>Social networks</legend>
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
                <span>Network</span>
                <input
                  list="networks"
                  value={readText(doc, [...networksPath, i, 'network'])}
                  onChange={(e) => onChange(setScalar(text, [...networksPath, i, 'network'], e.target.value))}
                />
              </label>
              {field([...networksPath, i, 'username'], 'Username')}
              {listControls(networksPath, i, networks.length)}
            </div>
          ))}
        <button type="button" className="sm add" onClick={() => onChange(addItem(text, networksPath, { network: 'GitHub', username: 'username' }))}>
          <Plus size={14} />
          Add network
        </button>
      </fieldset>

      {Object.entries(sections).map(([title, entries]) => {
        const sectionPath: Path = ['cv', 'sections', title]
        if (!Array.isArray(entries)) return null
        const sectionType = typeOf(entries[0])
        const textSection = entries.length > 0 && entries.every((e) => typeof e === 'string')
        return (
          <fieldset key={title}>
            <legend>
              {title} <span className="muted">{textSection ? 'Text' : (sectionType?.kind ?? '')}</span>
            </legend>
            {entries.map((entry, i) => {
              const entryPath = [...sectionPath, i]
              const type = typeOf(entry)
              return (
                <div key={i} className="entry">
                  <div className="entry-head">
                    <strong>
                      {typeof entry === 'string'
                        ? `Paragraph ${i + 1}`
                        : readText(doc, [...entryPath, type?.key ?? 'name']) || `Entry ${i + 1}`}
                    </strong>
                    {listControls(sectionPath, i, entries.length)}
                  </div>
                  {typeof entry === 'string' ? (
                    field(entryPath, 'Text', 'long')
                  ) : type ? (
                    <div className="grid">{type.fields.map(([k, label, kind]) => field([...entryPath, k], label, kind))}</div>
                  ) : (
                    <p className="muted">This entry type is only editable in the YAML tab.</p>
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
              Add {textSection ? 'paragraph' : (sectionType?.kind.toLowerCase() ?? 'entry')}
            </button>
          </fieldset>
        )
      })}
      <p className="muted form-msg">New sections, design and locale settings are edited in the YAML tab.</p>
    </div>
  )
}
