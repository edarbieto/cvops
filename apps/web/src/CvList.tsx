import { useEffect, useState, type FormEvent } from 'react'
import { createCv, deleteCv, listCvs, updateCv, type Cv } from './api'
import ImportCv from './ImportCv'
import { LANGUAGES } from './locales'
import { navigate } from './router'
import { useDialog } from './ui/dialogs'

const LOCALES = Object.entries(LANGUAGES)

const dateFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'short' })

export default function CvList() {
  const dialog = useDialog()
  const [cvs, setCvs] = useState<Cv[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [title, setTitle] = useState('')
  const [locale, setLocale] = useState('en')
  const [busy, setBusy] = useState(false)
  const [importing, setImporting] = useState(false)

  const reload = () => listCvs().then(setCvs, (e: Error) => setError(e.message))
  useEffect(() => {
    reload()
  }, [])

  async function onCreate(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const cv = await createCv(title, locale)
      navigate(`/cvs/${cv.id}`)
    } catch (err) {
      setError((err as Error).message)
      setBusy(false)
    }
  }

  async function act(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      await reload()
    } catch (err) {
      setError((err as Error).message)
    }
  }

  return (
    <>
      <h1>Your CVs</h1>
      <form className="new-cv" onSubmit={onCreate}>
        <input
          aria-label="Title"
          placeholder="New CV title, e.g. Backend engineer"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          maxLength={200}
          required
        />
        <select aria-label="Primary language" value={locale} onChange={(e) => setLocale(e.target.value)}>
          {LOCALES.map(([tag, name]) => (
            <option key={tag} value={tag}>
              {name}
            </option>
          ))}
        </select>
        <button type="submit" disabled={busy || !title.trim()}>
          Create from sample
        </button>
        <button type="button" onClick={() => setImporting((v) => !v)} aria-expanded={importing}>
          Import YAML…
        </button>
      </form>
      {importing && <ImportCv locales={LOCALES} onClose={() => setImporting(false)} />}
      {error && <p className="alert danger">{error}</p>}
      {cvs?.length === 0 && <p className="muted">No CVs yet.</p>}
      <ul className="cv-list">
        {cvs?.map((cv) => (
          <li key={cv.id} className={cv.archived_at ? 'archived' : undefined}>
            <a
              href={`/cvs/${cv.id}`}
              onClick={(e) => {
                e.preventDefault()
                navigate(`/cvs/${cv.id}`)
              }}
            >
              {cv.title}
            </a>
            <span className="muted">
              {cv.locales.join(' · ')} · edited {dateFormat.format(new Date(cv.updated_at))}
              {cv.archived_at && ' · archived'}
            </span>
            <span className="actions">
              <button type="button" onClick={() => act(() => updateCv(cv.id, { archived: !cv.archived_at }))}>
                {cv.archived_at ? 'Unarchive' : 'Archive'}
              </button>
              <button
                type="button"
                className="danger"
                onClick={async () => {
                  const ok = await dialog.confirm({
                    title: `Delete “${cv.title}”?`,
                    body: 'Its draft, versions, translations and share links go too. Applications keep their PDFs. This cannot be undone.',
                    confirmLabel: 'Delete CV',
                    danger: true,
                    typeToConfirm: cv.title,
                  })
                  if (ok) act(() => deleteCv(cv.id))
                }}
              >
                Delete
              </button>
            </span>
          </li>
        ))}
      </ul>
    </>
  )
}
