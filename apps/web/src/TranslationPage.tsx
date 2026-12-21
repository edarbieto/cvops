import {
  ArrowCounterClockwise,
  ArrowLeft,
  Check,
  CircleNotch,
  Copy,
  DotsThree,
  Lock,
  PencilSimple,
  Sparkle,
  Translate,
  Trash,
  Warning,
  WarningCircle,
} from '@phosphor-icons/react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import {
  ApiError,
  createTranslation,
  deleteTranslation,
  formatContent,
  getCv,
  getDraft,
  getInstance,
  getTranslation,
  getVersion,
  restoreVersion,
  saveTranslation,
  type Cv,
  type Translation,
  type Version,
} from './api'
import ExportMenu from './ExportMenu'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
import EditorTools from './editor/EditorTools'
import WrapButton from './editor/WrapButton'
import YamlEditor, { type EditorApi } from './editor/YamlEditor'
import FormView from './form/FormView'
import type { Messages } from './i18n/en'
import { errorText, useT } from './i18n/i18n'
import { CV_LANGUAGES } from './locales'
import Paper from './preview/Paper'
import { usePreview } from './preview/usePreview'
import { app, navigate } from './router'
import { useDialog } from './ui/dialogs'
import Menu from './ui/Menu'
import Tabs from './ui/Tabs'
import { tabPanel } from './ui/tabPanel'
import PaneSwitch, { type Pane } from './editor/PaneSwitch'
import { editorTabs } from './editor/tabs'
import { useOnline } from './ui/online'
import { usePrefs } from './ui/prefs'
import { useToast } from './ui/toasts'

// How often a pending machine translation is checked (it takes about a minute).
const PENDING_POLL_MS = 3000

type Props = { cvId: string; number: number; locale: string }

function statusText(t: Messages, status: Translation['translation_status']): string {
  return status === 'pending' ? t.translation.translatingStatus : status === 'failed' ? t.translation.aiFailed : ''
}

function translationError(t: Messages, err: unknown): string {
  if (err instanceof ApiError && err.code === 'CV_INVALID') return t.translation.fixBeforeSave
  return errorText(t, err)
}

/**
 * One language of a saved version. A translation (ADR-007) is made on request, by machine
 * or by hand, then edited freely: there is no draft, changes stay in this page until
 * "Save". The base language is the version as saved, read-only: it changes only through
 * the draft ("Edit in draft" restores it there, ADR-006).
 */
export default function TranslationPage({ cvId, number, locale }: Props) {
  const t = useT()
  const online = useOnline()
  // Phones only: which half of the workspace is shown.
  const [pane, setPane] = useState<Pane>('edit')
  const toast = useToast()
  const dialog = useDialog()
  const [cv, setCv] = useState<Cv | null>(null)
  const [version, setVersion] = useState<Version | null>(null)
  const [machine, setMachine] = useState(false)
  // undefined: loading; null: this version has no translation in this language yet.
  const [translation, setTranslation] = useState<Translation | null | undefined>(undefined)
  const [loadError, setLoadError] = useState<string | null>(null)
  const [initial, setInitial] = useState<string | null>(null)
  const [docKey, setDocKey] = useState(0)
  const [content, setContent] = useState('')
  const { prefs } = usePrefs()
  const [leftTab, setLeftTab] = useState(prefs.editor_view)
  const tabsId = useId()
  const cvTitle = cv?.title
  useEffect(() => {
    if (cvTitle) document.title = `${cvTitle} (${t.fmt.language(locale)}) · CVOps`
  }, [cvTitle, locale, t])
  const [showProblems, setShowProblems] = useState(false)
  const [conflict, setConflict] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const preview = usePreview()
  const { diagnostics, show: showPreview, edit: editPreview } = preview
  const editorApi = useRef<EditorApi | null>(null)
  // The content as last loaded or saved; the editor differs from it until "Save".
  const [saved, setSaved] = useState('')

  /** Shows a translation from the server in the editor (or its status when it has no content). */
  const apply = useCallback(
    (next: Translation | null) => {
      setTranslation(next)
      setConflict(null)
      if (next?.content === undefined) return
      setSaved(next.content)
      setInitial(next.content)
      setContent(next.content)
      setDocKey((k) => k + 1)
      showPreview(next.content)
    },
    [showPreview],
  )

  const loadTranslation = useCallback(async () => {
    try {
      apply(await getTranslation(cvId, number, locale))
    } catch (err) {
      if (err instanceof ApiError && err.code === 'CONTENT_PENDING') {
        // Pending or failed machine translation: the version lists its status.
        const v = await getVersion(cvId, number)
        setVersion(v)
        const row = v.locales.find((l) => l.locale === locale)
        setTranslation(row ? { ...row, provider: null } : null)
      } else if (err instanceof ApiError && err.code === 'VERSION_NOT_FOUND') {
        setTranslation(null)
      } else {
        throw err
      }
    }
  }, [cvId, number, locale, apply])

  useEffect(() => {
    Promise.all([getCv(cvId), getVersion(cvId, number), getInstance()])
      .then(([c, v, instance]) => {
        setCv(c)
        setVersion(v)
        setMachine(instance.translation.enabled)
        return loadTranslation()
      })
      .catch((e) => setLoadError(errorText(t, e)))
    // Loaded once per translation; the language only words the error.
  }, [cvId, number, loadTranslation]) // eslint-disable-line react-hooks/exhaustive-deps

  // A pending machine translation is polled until it is done or failed.
  const pending = translation?.translation_status === 'pending'
  useEffect(() => {
    if (!pending) return
    const timer = window.setInterval(() => {
      loadTranslation().catch(() => {})
    }, PENDING_POLL_MS)
    return () => window.clearInterval(timer)
  }, [pending, loadTranslation])

  const dirty = initial !== null && content !== saved
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (dirty) e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [dirty])

  const onChange = useCallback(
    (text: string) => {
      setContent(text)
      editPreview(text)
    },
    [editPreview],
  )

  async function act(action: () => Promise<void>) {
    setBusy(true)
    try {
      await action()
    } catch (err) {
      toast({ kind: 'error', title: translationError(t, err) })
    } finally {
      setBusy(false)
    }
  }

  function onSave(ifRevision = translation?.revision) {
    if (ifRevision === undefined) return
    const text = content
    void act(async () => {
      try {
        // Stored formatted by the server, like versions: the editor takes that text.
        const next = await saveTranslation(cvId, number, locale, text, ifRevision)
        const stored = next.content ?? text
        if (stored !== text) editorApi.current?.replace(stored)
        setSaved(stored)
        setTranslation(next)
        setConflict(null)
        toast({ title: t.translation.saved })
      } catch (err) {
        if (err instanceof ApiError && err.code === 'TRANSLATION_CONFLICT') {
          setConflict(Number(err.details.revision))
          return
        }
        throw err
      }
    })
  }

  async function onCreate(method: 'machine' | 'copy', replace: boolean) {
    if (replace) {
      const ok = await dialog.confirm({
        title: method === 'machine' ? t.translation.againTitle : t.translation.overTitle,
        body: t.translation.replaceBody(t.fmt.language(locale), dirty),
        confirmLabel: method === 'machine' ? t.translation.againConfirm : t.translation.overConfirm,
      })
      if (!ok) return
    }
    void act(async () => {
      const res = await createTranslation(cvId, number, locale, method, replace)
      setInitial(null)
      apply(res.translation)
      setVersion(await getVersion(cvId, number))
    })
  }

  async function onDelete() {
    const ok = await dialog.confirm({
      title: t.translation.deleteTitle(t.fmt.language(locale), number),
      body: t.translation.deleteBody(number),
      confirmLabel: t.translation.deleteConfirm,
      danger: true,
    })
    if (!ok) return
    void act(async () => {
      await deleteTranslation(cvId, number, locale)
      navigate(`/cvs/${cvId}`)
    })
  }

  async function onDiscard() {
    const ok = await dialog.confirm({
      title: t.common.discardChanges,
      body: t.translation.discardBody,
      confirmLabel: t.common.discard,
    })
    if (!ok) return
    editorApi.current?.replace(saved)
  }

  if (loadError) return <p className="alert danger">{loadError}</p>
  if (!cv || !version || translation === undefined) return null

  /** Opens the version in the draft: restores it there unless the draft already holds it. */
  async function onEditInDraft() {
    setBusy(true)
    try {
      const d = await getDraft(cvId)
      if (d.base_version !== number || d.dirty) {
        const ok =
          !d.dirty ||
          (await dialog.confirm({ title: t.editor.restoreTitle(number), body: t.editor.restoreBody, confirmLabel: t.editor.restoreConfirm(number) }))
        if (!ok) return
        await restoreVersion(cvId, number, d.revision)
        toast({ title: t.editor.restored(number) })
      }
      navigate(`/cvs/${cvId}`)
    } catch (err) {
      toast({ kind: 'error', title: errorText(t, err) })
    } finally {
      setBusy(false)
    }
  }

  const back = (
    <a
      className="button ghost icon"
      href={app(`/cvs/${cvId}`)}
      aria-label={t.translation.backTo(cv.title)}
      title={cv.title}
      onClick={async (e) => {
        e.preventDefault()
        const leave =
          !dirty ||
          (await dialog.confirm({ title: t.translation.leaveTitle, body: t.translation.leaveBody, confirmLabel: t.translation.leave }))
        if (leave) navigate(`/cvs/${cvId}`)
      }}
    >
      <ArrowLeft size={16} />
    </a>
  )
  const name = t.fmt.language(locale)

  // The base language is shown read-only below; only unsupported languages stop here.
  if (!(CV_LANGUAGES as readonly string[]).includes(locale)) {
    return (
      <div className="cv-page">
        <div className="cv-head">{back}</div>
        <p className="alert danger">{t.translation.unsupported(locale)}</p>
      </div>
    )
  }

  // No content yet: start one, or wait for / retry the machine translation.
  if (translation === null || translation.content === undefined) {
    const status = translation?.translation_status
    return (
      <div className="cv-page">
        <div className="cv-head">
          {back}
          <h1>{cv.title}</h1>
          <span className="tag">v{number}</span>
          <span className="tag solid">{locale}</span>
        </div>
        <LanguageBar cvId={cvId} version={version} current={locale} primary={cv.primary_locale} />
        <div className="state translation-start">
          {status === 'pending' ? (
            <>
              <CircleNotch size={20} className="spin muted" />
              <b role="status">{t.translation.translatingTo(number, name)}</b>
              <p className="muted">{t.translation.takesAMinute}</p>
            </>
          ) : (
            <>
              {status === 'failed' ? <WarningCircle size={20} className="danger-text" /> : <Translate size={20} className="muted" />}
              <b>{status === 'failed' ? t.translation.failedTitle(name) : t.translation.noneTitle(number, name)}</b>
              <p className="muted">{status === 'failed' ? t.translation.failedBody : t.translation.noneBody}</p>
              <div className="page-actions">
                {machine && (
                  <button type="button" className="primary" disabled={busy || !online} onClick={() => onCreate('machine', status === 'failed')}>
                    <Sparkle size={16} />
                    {status === 'failed' ? t.translation.tryAiAgain : t.translation.translateAi}
                  </button>
                )}
                <button type="button" disabled={busy || !online} onClick={() => onCreate('copy', status === 'failed')}>
                  <PencilSimple size={16} />
                  {t.translation.translateByHand}
                </button>
              </div>
            </>
          )}
        </div>
      </div>
    )
  }

  const problems = countProblems(t, diagnostics)
  const isBase = locale === cv.primary_locale
  const form = <FormView text={content} onChange={(text) => editorApi.current?.replace(text)} diagnostics={diagnostics} />
  return (
    <div className="cv-page">
      <div className="cv-head">
        {back}
        <h1>{cv.title}</h1>
        <span className="tag">v{number}</span>
        <span className="tag solid head-locale">{locale}</span>
        {isBase ? (
          <span className="tag lower head-origin">{t.translation.base}</span>
        ) : (
          <span className="tag lower head-origin" title={translation.provider ? t.translation.provider(translation.provider) : undefined}>
            {translation.origin === 'machine' ? (
              <>
                <Sparkle size={10} />
                {t.translation.aiTag}
              </>
            ) : (
              t.translation.byHandTag
            )}
          </span>
        )}
        {!isBase && (
          <span className={`status ${dirty ? 'unsaved' : 'saved'}`}>
            {dirty ? t.common.unsaved : t.common.saved}
          </span>
        )}
        {/* Saving is announced by its toast; screen readers hear only a conflict here. */}
        <span className="sr-only" role="status">
          {conflict !== null ? t.translation.conflict : ''}
        </span>
        <span className="spacer" />
        <PaneSwitch value={pane} onChange={setPane} inHead />
        <ExportMenu
          cvId={cvId}
          locale={locale}
          version={number}
          before={async () => {
            if (dirty) toast({ kind: 'error', title: t.translation.saveFirst })
            return !dirty
          }}
        />
        {isBase ? (
          <button type="button" className="primary" disabled={busy || !online} title={t.translation.editInDraftTitle} onClick={() => void onEditInDraft()}>
            <PencilSimple size={16} />
            {t.translation.editInDraft}
          </button>
        ) : (
          <>
            <button
              type="button"
              className="primary"
              disabled={busy || !online || !dirty || problems.errors > 0}
              title={!online ? t.editor.needsConnection : problems.errors > 0 ? t.common.fixYamlFirst : undefined}
              onClick={() => onSave()}
            >
              <Check size={16} />
              {t.translation.save}
            </button>
            <Menu
              className="icon"
              label={t.common.moreActions}
              disabled={busy}
              trigger={<DotsThree size={16} weight="bold" />}
              items={[
                ...(machine
                  ? [{ label: t.translation.againItem, icon: <Sparkle size={16} />, onSelect: () => void onCreate('machine', true) }]
                  : []),
                { label: t.translation.overItem, icon: <Copy size={16} />, onSelect: () => void onCreate('copy', true) },
                { label: t.common.discardChangesItem, icon: <ArrowCounterClockwise size={16} />, disabled: !dirty, onSelect: () => void onDiscard() },
                { separator: true },
                { label: t.translation.deleteItem, icon: <Trash size={16} />, danger: true, onSelect: () => void onDelete() },
              ]}
            />
          </>
        )}
      </div>
      {conflict !== null && (
        <div className="alert warning">
          <Warning size={16} />
          <span className="spacer">{t.translation.conflict}</span>
          <button type="button" className="sm" onClick={() => void act(loadTranslation)}>
            {t.translation.loadTheirs}
          </button>
          <button type="button" className="sm" onClick={() => onSave(conflict)}>
            {t.translation.keepMine}
          </button>
        </div>
      )}
      <LanguageBar cvId={cvId} version={version} current={locale} primary={cv.primary_locale} />
      <PaneSwitch value={pane} onChange={setPane} />
      <div className="workspace" data-pane={pane}>
        <section className="pane">
          <Tabs idBase={tabsId} label={t.editor.tabsEditor} tabs={editorTabs(t)} value={leftTab} onChange={setLeftTab}>
            {isBase && (
              <span className="editor-tools">
                <span className="read-only-note" title={t.translation.readOnlyTitle}>
                  <Lock size={14} />
                  {t.translation.readOnlyTag}
                </span>
                {leftTab === 'yaml' && <WrapButton />}
              </span>
            )}
            {leftTab === 'yaml' && !isBase && (
              <EditorTools
                onFormat={() => {
                  // As the server formats it; typing while the request runs wins.
                  const sent = content
                  formatContent(sent)
                    .then((text) => {
                      if (text !== sent && editorApi.current?.text() === sent) editorApi.current?.replace(text)
                    })
                    .catch((err) => toast({ kind: 'error', title: errorText(t, err) }))
                }}
              />
            )}
          </Tabs>
          <div className="editor-host" hidden={leftTab !== 'yaml'} {...tabPanel(tabsId, 'yaml')}>
            <YamlEditor
              key={docKey}
              initial={initial ?? ''}
              onChange={onChange}
              diagnostics={diagnostics}
              label={t.editor.yamlLabel(locale)}
              onReady={(api) => (editorApi.current = api)}
              readOnly={isBase}
            />
          </div>
          {leftTab === 'form' && (
            <div className="tab-panel" {...tabPanel(tabsId, 'form')}>
              {/* A disabled fieldset makes every field of the form read-only at once. */}
              {isBase ? (
                <fieldset disabled className="read-only-form">
                  {form}
                </fieldset>
              ) : (
                form
              )}
            </div>
          )}
          {showProblems && diagnostics.length > 0 && (
            <div className="problems-panel" role="region" aria-label={t.editor.problems}>
              <ProblemsList
                diagnostics={diagnostics}
                onSelect={(d) => {
                  setLeftTab('yaml')
                  requestAnimationFrame(() => editorApi.current?.goTo(d.line!, d.column))
                }}
              />
            </div>
          )}
          <footer className="pane-foot">
            {diagnostics.length > 0 ? (
              <button
                type="button"
                className={`problems-toggle ${problems.errors ? 'bad' : 'warn'}`}
                aria-expanded={showProblems}
                onClick={() => setShowProblems((v) => !v)}
              >
                <span aria-hidden>{showProblems ? '▾' : '▸'}</span> {problems.label}
              </button>
            ) : (
              <span className="muted">
                <b className="mono">{locale.toUpperCase()}</b> · YAML ·{' '}
                {isBase
                  ? t.translation.readOnly
                  : statusText(t, translation.translation_status) ||
                    (translation.outdated ? t.translation.outdated : t.translation.revision(translation.revision))}
              </span>
            )}
          </footer>
        </section>
        <section className="pane preview">
          <Paper url={preview.url} pageRatio={preview.pageRatio} stale={preview.stale} alt={`${t.common.previewAlt} (${name})`} onLoad={preview.onLoad} />
          {preview.errors.length > 0 && <pre className="alert danger compile-errors">{preview.errors.join('\n')}</pre>}
        </section>
      </div>
    </div>
  )
}

/** The languages of one version: the base (read-only) and each translation. */
export function LanguageBar({
  cvId,
  version,
  current,
  primary,
}: {
  cvId: string
  version: Version
  current?: string
  primary: string
}) {
  const t = useT()
  return (
    <nav className="language-bar" aria-label={t.translation.languagesOf(version.number)}>
      {version.locales.map((l) => {
        const href = `/cvs/${cvId}/versions/${version.number}/${l.locale}`
        const status =
          l.translation_status === 'pending' ? t.translation.pending : l.translation_status === 'failed' ? t.translation.failed : ''
        return (
          <a
            key={l.locale}
            href={app(href)}
            className={`language-link${l.translation_status === 'failed' ? ' failed' : ''}`}
            aria-current={l.locale === current ? 'page' : undefined}
            onClick={(e) => {
              e.preventDefault()
              navigate(href)
            }}
          >
            <b className="mono">{l.locale.toUpperCase()}</b>
            {t.fmt.language(l.locale)}
            {l.locale === primary ? <span className="muted">{t.translation.base}</span> : status && <span className="muted">{status}</span>}
          </a>
        )
      })}
    </nav>
  )
}
