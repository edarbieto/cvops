import { Archive, ArrowCounterClockwise, DotsThree, FileText, PencilSimple, Plus, Trash, UploadSimple, WarningCircle } from '@phosphor-icons/react'
import { useEffect, useState, type FormEvent } from 'react'
import { createCv, deleteCv, listCvs, updateCv, type Cv } from './api'
import ImportCv from './ImportCv'
import { LANGUAGES, languageName } from './locales'
import { navigate } from './router'
import { useDialog } from './ui/dialogs'
import Menu from './ui/Menu'
import { dateTime, timeAgo } from './ui/time'
import { useToast } from './ui/toasts'

const LOCALES = Object.entries(LANGUAGES)

type Panel = 'new' | 'import' | null

export default function CvList() {
  const dialog = useDialog()
  const toast = useToast()
  const [cvs, setCvs] = useState<Cv[] | null>(null)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [panel, setPanel] = useState<Panel>(null)

  const reload = () =>
    listCvs().then(
      (list) => {
        setCvs(list)
        setLoadError(null)
      },
      (e: Error) => setLoadError(e.message),
    )
  useEffect(() => {
    reload()
  }, [])

  async function act(fn: () => Promise<unknown>, done?: string) {
    try {
      await fn()
      await reload()
      if (done) toast({ title: done })
    } catch (err) {
      toast({ kind: 'error', title: (err as Error).message })
    }
  }

  async function rename(cv: Cv) {
    const title = await dialog.prompt({ title: 'Rename CV', label: 'Title', initial: cv.title, confirmLabel: 'Rename', maxLength: 200 })
    if (title && title !== cv.title) await act(() => updateCv(cv.id, { title }))
  }

  async function remove(cv: Cv) {
    const ok = await dialog.confirm({
      title: `Delete “${cv.title}”?`,
      body: 'Its draft, versions, translations and share links go too. Applications keep their PDFs. This cannot be undone.',
      confirmLabel: 'Delete CV',
      danger: true,
      typeToConfirm: cv.title,
    })
    if (ok) await act(() => deleteCv(cv.id), `“${cv.title}” deleted`)
  }

  const versions = cvs?.reduce((n, cv) => n + (cv.latest_version ?? 0), 0) ?? 0
  return (
    <div className="cv-index">
      <div className="page-head">
        <div>
          <h1>Your CVs</h1>
          {cvs && cvs.length > 0 && (
            <p className="muted small">
              {cvs.length} {cvs.length === 1 ? 'CV' : 'CVs'} · {versions} {versions === 1 ? 'version' : 'versions'}
            </p>
          )}
        </div>
        <div className="page-actions">
          <button type="button" onClick={() => setPanel(panel === 'import' ? null : 'import')} aria-expanded={panel === 'import'}>
            <UploadSimple size={16} />
            Import
          </button>
          <button type="button" className="primary" onClick={() => setPanel(panel === 'new' ? null : 'new')} aria-expanded={panel === 'new'}>
            <Plus size={16} />
            New CV
          </button>
        </div>
      </div>

      {panel === 'new' && <NewCv onClose={() => setPanel(null)} />}
      {panel === 'import' && <ImportCv locales={LOCALES} onClose={() => setPanel(null)} />}

      {loadError ? (
        <div className="state">
          <WarningCircle size={20} className="muted" />
          <b>Couldn’t load your CVs</b>
          <p className="muted">{loadError}</p>
          <button type="button" onClick={() => reload()}>
            <ArrowCounterClockwise size={16} />
            Try again
          </button>
        </div>
      ) : cvs === null ? (
        <div className="list" aria-busy="true" aria-label="Loading your CVs">
          {[0, 1, 2].map((n) => (
            <div key={n} className="row">
              <span className="skeleton" style={{ width: `${60 - n * 12}%` }} />
            </div>
          ))}
        </div>
      ) : cvs.length === 0 ? (
        panel === null && (
          <div className="state">
            <FileText size={20} className="muted" />
            <b>No CVs yet</b>
            <p className="muted">Start from a sample in your language, or import a rendercv YAML.</p>
            <div className="page-actions">
              <button type="button" className="primary" onClick={() => setPanel('new')}>
                <Plus size={16} />
                New CV
              </button>
              <button type="button" onClick={() => setPanel('import')}>
                <UploadSimple size={16} />
                Import
              </button>
            </div>
          </div>
        )
      ) : (
        <ul className="list">
          {cvs.map((cv) => (
            <li key={cv.id} className={`row cv-row${cv.archived_at ? ' archived' : ''}`}>
              <FileText size={16} className="muted" aria-hidden />
              <a
                className="row-main"
                href={`/cvs/${cv.id}`}
                onClick={(e) => {
                  e.preventDefault()
                  navigate(`/cvs/${cv.id}`)
                }}
              >
                <span className="row-title">{cv.title}</span>
                <span className="row-meta" title={dateTime(cv.updated_at)}>
                  Edited {timeAgo(cv.updated_at)} · {cv.latest_version === null ? 'no versions yet' : <span className="mono">v{cv.latest_version}</span>}
                </span>
              </a>
              <span className="row-tags">
                {cv.archived_at && <span className="tag lower">archived</span>}
                {[cv.primary_locale, ...cv.locales.filter((l) => l !== cv.primary_locale)].map((l) => (
                  <span key={l} className={`tag${l === cv.primary_locale ? ' solid' : ''}`} title={languageName(l)}>
                    {l}
                  </span>
                ))}
              </span>
              <Menu
                className="ghost icon"
                label={`Actions for ${cv.title}`}
                trigger={<DotsThree size={16} weight="bold" />}
                items={[
                  { label: 'Rename…', icon: <PencilSimple size={16} />, onSelect: () => void rename(cv) },
                  {
                    label: cv.archived_at ? 'Unarchive' : 'Archive',
                    icon: <Archive size={16} />,
                    onSelect: () =>
                      void act(() => updateCv(cv.id, { archived: !cv.archived_at }), cv.archived_at ? `“${cv.title}” unarchived` : `“${cv.title}” archived`),
                  },
                  { separator: true },
                  { label: 'Delete CV…', icon: <Trash size={16} />, danger: true, onSelect: () => void remove(cv) },
                ]}
              />
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

/** Title and base language of a new CV, which starts from the rendercv sample. */
function NewCv({ onClose }: { onClose: () => void }) {
  const toast = useToast()
  const [title, setTitle] = useState('')
  const [locale, setLocale] = useState('en')
  const [busy, setBusy] = useState(false)

  async function onCreate(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    try {
      const cv = await createCv(title.trim(), locale)
      navigate(`/cvs/${cv.id}`)
    } catch (err) {
      toast({ kind: 'error', title: 'CV not created', description: (err as Error).message })
      setBusy(false)
    }
  }

  return (
    <form className="panel" onSubmit={onCreate} aria-label="New CV">
      <div className="panel-head">
        <h2>New CV</h2>
        <span className="muted small">Starts from a sample you then edit.</span>
      </div>
      <div className="panel-row">
        <label className="field grow">
          <span>Title</span>
          <input autoFocus placeholder="e.g. Backend Engineer" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required />
        </label>
        <label className="field">
          <span>Base language</span>
          <select value={locale} onChange={(e) => setLocale(e.target.value)}>
            {LOCALES.map(([tag, name]) => (
              <option key={tag} value={tag}>
                {name}
              </option>
            ))}
          </select>
        </label>
      </div>
      <div className="panel-foot">
        <button type="button" onClick={onClose}>
          Cancel
        </button>
        <button type="submit" className="primary" disabled={busy || !title.trim()}>
          <Plus size={16} />
          Create CV
        </button>
      </div>
    </form>
  )
}
