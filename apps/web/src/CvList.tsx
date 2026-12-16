import { Archive, ArrowCounterClockwise, DotsThree, FileText, PencilSimple, Plus, Trash, UploadSimple, WarningCircle } from '@phosphor-icons/react'
import { useEffect, useState, type FormEvent } from 'react'
import { createCv, deleteCv, listCvs, updateCv, type Cv } from './api'
import ImportCv from './ImportCv'
import { errorText, useT } from './i18n/i18n'
import { CV_LANGUAGES } from './locales'
import { app, navigate } from './router'
import ThemePicker from './ui/ThemePicker'
import { useThemes } from './ui/themes'
import { useDialog } from './ui/dialogs'
import Menu from './ui/Menu'
import { useToast } from './ui/toasts'

type Panel = 'new' | 'import' | null

export default function CvList() {
  const t = useT()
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
      (e) => setLoadError(errorText(t, e)),
    )
  useEffect(() => {
    reload()
    // Once on mount; later reloads follow the user's actions.
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  async function act(fn: () => Promise<unknown>, done?: string) {
    try {
      await fn()
      await reload()
      if (done) toast({ title: done })
    } catch (err) {
      toast({ kind: 'error', title: errorText(t, err) })
    }
  }

  async function rename(cv: Cv) {
    const title = await dialog.prompt({
      title: t.common.renameCv,
      label: t.common.title,
      initial: cv.title,
      confirmLabel: t.common.rename,
      maxLength: 200,
    })
    if (title && title !== cv.title) await act(() => updateCv(cv.id, { title }))
  }

  async function remove(cv: Cv) {
    const ok = await dialog.confirm({
      title: t.cvList.deleteTitle(cv.title),
      body: t.cvList.deleteBody,
      confirmLabel: t.cvList.deleteConfirm,
      danger: true,
      typeToConfirm: cv.title,
    })
    if (ok) await act(() => deleteCv(cv.id), t.cvList.deleted(cv.title))
  }

  const versions = cvs?.reduce((n, cv) => n + (cv.latest_version ?? 0), 0) ?? 0
  return (
    <div className="cv-index">
      <div className="page-head">
        <div>
          <h1>{t.cvList.heading}</h1>
          {cvs && cvs.length > 0 && <p className="muted small">{t.cvList.summary(cvs.length, versions)}</p>}
        </div>
        <div className="page-actions">
          <button type="button" onClick={() => setPanel(panel === 'import' ? null : 'import')} aria-expanded={panel === 'import'}>
            <UploadSimple size={16} />
            {t.cvList.import}
          </button>
          <button type="button" className="primary" onClick={() => setPanel(panel === 'new' ? null : 'new')} aria-expanded={panel === 'new'}>
            <Plus size={16} />
            {t.cvList.newCv}
          </button>
        </div>
      </div>

      {panel === 'new' && <NewCv onClose={() => setPanel(null)} />}
      {panel === 'import' && <ImportCv onClose={() => setPanel(null)} />}

      {loadError ? (
        <div className="state">
          <WarningCircle size={20} className="muted" />
          <b>{t.cvList.loadFailed}</b>
          <p className="muted">{loadError}</p>
          <button type="button" onClick={() => reload()}>
            <ArrowCounterClockwise size={16} />
            {t.common.tryAgain}
          </button>
        </div>
      ) : cvs === null ? (
        <div className="list" aria-busy="true" aria-label={t.cvList.loading}>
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
            <b>{t.common.noCvsYet}</b>
            <p className="muted">{t.cvList.emptyBody}</p>
            <div className="page-actions">
              <button type="button" className="primary" onClick={() => setPanel('new')}>
                <Plus size={16} />
                {t.cvList.newCv}
              </button>
              <button type="button" onClick={() => setPanel('import')}>
                <UploadSimple size={16} />
                {t.cvList.import}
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
                href={app(`/cvs/${cv.id}`)}
                onClick={(e) => {
                  e.preventDefault()
                  navigate(`/cvs/${cv.id}`)
                }}
              >
                <span className="row-title">{cv.title}</span>
                <span className="row-meta" title={t.fmt.dateTime(cv.updated_at)}>
                  {t.cvList.edited(t.fmt.timeAgo(cv.updated_at))} ·{' '}
                  {cv.latest_version === null ? t.cvList.noVersions : <b className="mono">V{cv.latest_version}</b>}
                </span>
              </a>
              <span className="row-tags">
                {cv.archived_at && <span className="tag lower">{t.cvList.archivedTag}</span>}
                {[cv.primary_locale, ...cv.locales.filter((l) => l !== cv.primary_locale)].map((l) => (
                  <span key={l} className={`tag${l === cv.primary_locale ? ' solid' : ''}`} title={t.fmt.language(l)}>
                    {l}
                  </span>
                ))}
              </span>
              <Menu
                className="ghost icon"
                label={t.common.actionsFor(cv.title)}
                trigger={<DotsThree size={16} weight="bold" />}
                items={[
                  { label: t.common.renameItem, icon: <PencilSimple size={16} />, onSelect: () => void rename(cv) },
                  {
                    label: cv.archived_at ? t.cvList.unarchive : t.cvList.archive,
                    icon: <Archive size={16} />,
                    onSelect: () =>
                      void act(
                        () => updateCv(cv.id, { archived: !cv.archived_at }),
                        cv.archived_at ? t.cvList.unarchived(cv.title) : t.cvList.archived(cv.title),
                      ),
                  },
                  { separator: true },
                  { label: t.cvList.deleteItem, icon: <Trash size={16} />, danger: true, onSelect: () => void remove(cv) },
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
  const t = useT()
  const toast = useToast()
  const [title, setTitle] = useState('')
  const [locale, setLocale] = useState('en')
  const [theme, setTheme] = useState('classic')
  const themes = useThemes()
  const [busy, setBusy] = useState(false)

  async function onCreate(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    try {
      const cv = await createCv(title.trim(), locale, theme)
      navigate(`/cvs/${cv.id}`)
    } catch (err) {
      toast({ kind: 'error', title: t.cvList.notCreated, description: errorText(t, err) })
      setBusy(false)
    }
  }

  return (
    <form className="panel" onSubmit={onCreate} aria-label={t.cvList.newHeading}>
      <div className="panel-head">
        <h2>{t.cvList.newHeading}</h2>
        <span className="muted small">{t.cvList.newHint}</span>
      </div>
      <div className="panel-row">
        <label className="field grow">
          <span>{t.common.title}</span>
          <input autoFocus placeholder={t.cvList.titlePlaceholder} value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required />
        </label>
        <label className="field">
          <span>{t.common.baseLanguage}</span>
          <select value={locale} onChange={(e) => setLocale(e.target.value)}>
            {CV_LANGUAGES.map((tag) => (
              <option key={tag} value={tag}>
                {t.fmt.language(tag)}
              </option>
            ))}
          </select>
        </label>
      </div>
      {themes && themes.length > 1 && (
        <div className="panel-row">
          <div className="field grow">
            <span id="new-cv-theme">{t.cvList.theme}</span>
            <ThemePicker themes={themes} value={theme} onChange={setTheme} label={t.cvList.theme} />
          </div>
        </div>
      )}
      <div className="panel-foot">
        <button type="button" onClick={onClose}>
          {t.common.cancel}
        </button>
        <button type="submit" className="primary" disabled={busy || !title.trim()}>
          <Plus size={16} />
          {t.cvList.create}
        </button>
      </div>
    </form>
  )
}
