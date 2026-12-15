import {
  ArrowCounterClockwise,
  ArrowLeft,
  Check,
  CircleNotch,
  Copy,
  DotsThree,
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
  getCv,
  getInstance,
  getTranslation,
  getVersion,
  saveTranslation,
  type Cv,
  type Translation,
  type Version,
} from './api'
import ExportMenu from './ExportMenu'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
import EditorTools from './editor/EditorTools'
import { useWrap } from './editor/wrap'
import { formatYaml } from './form/yamlEdit'
import YamlEditor, { type EditorApi } from './editor/YamlEditor'
import FormView from './form/FormView'
import { languageName, LANGUAGES } from './locales'
import { usePreview } from './preview/usePreview'
import { navigate } from './router'
import { useDialog } from './ui/dialogs'
import Menu from './ui/Menu'
import Tabs from './ui/Tabs'
import { tabPanel } from './ui/tabPanel'
import { EDITOR_TABS } from './editor/tabs'
import { useToast } from './ui/toasts'

// How often a pending machine translation is checked (it takes about a minute).
const PENDING_POLL_MS = 3000

type Props = { cvId: string; number: number; locale: string }

const STATUS_TEXT: Record<Translation['translation_status'], string> = {
  none: '',
  pending: 'Translating…',
  done: '',
  failed: 'AI translation failed',
}

function errorText(err: unknown): string {
  if (!(err instanceof ApiError)) return err instanceof Error ? err.message : String(err)
  switch (err.code) {
    case 'CV_INVALID':
      return 'Fix the YAML errors before saving.'
    case 'TRANSLATION_QUOTA_EXCEEDED':
      return 'Your monthly AI-translation quota is used up. You can still translate by hand.'
    case 'TRANSLATION_IN_USE':
      return 'This translation was sent with a job application or is shared, so it cannot change.'
    case 'TRANSLATION_DISABLED':
      return 'AI translation is turned off on this instance.'
    default:
      return err.message
  }
}

/**
 * One translation of a saved version (ADR-007): made on request, by machine or by hand,
 * then edited freely. There is no draft: changes stay in this page until "Save".
 */
export default function TranslationPage({ cvId, number, locale }: Props) {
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
  const [leftTab, setLeftTab] = useState<'yaml' | 'form'>('yaml')
  const tabsId = useId()
  const cvTitle = cv?.title
  useEffect(() => {
    if (cvTitle) document.title = `${cvTitle} (${languageName(locale)}) · CVOps`
  }, [cvTitle, locale])
  const [showProblems, setShowProblems] = useState(false)
  const [conflict, setConflict] = useState<number | null>(null)
  const [busy, setBusy] = useState(false)
  const preview = usePreview()
  const { diagnostics, show: showPreview, edit: editPreview } = preview
  const editorApi = useRef<EditorApi | null>(null)
  const [wrap, toggleWrap] = useWrap()
  // The content as last loaded or saved; the editor differs from it until "Save".
  const [saved, setSaved] = useState('')

  /** Shows a translation from the server in the editor (or its status when it has no content). */
  const apply = useCallback(
    (t: Translation | null) => {
      setTranslation(t)
      setConflict(null)
      if (t?.content === undefined) return
      setSaved(t.content)
      setInitial(t.content)
      setContent(t.content)
      setDocKey((k) => k + 1)
      showPreview(t.content)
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
      .catch((e: Error) => setLoadError(e.message))
  }, [cvId, number, loadTranslation])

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
      toast({ kind: 'error', title: errorText(err) })
    } finally {
      setBusy(false)
    }
  }

  function onSave(ifRevision = translation?.revision) {
    if (ifRevision === undefined) return
    // Saved in canonical layout, like versions.
    const text = formatYaml(content)
    if (text !== content) editorApi.current?.replace(text)
    void act(async () => {
      try {
        const t = await saveTranslation(cvId, number, locale, text, ifRevision)
        setSaved(text)
        setTranslation(t)
        setConflict(null)
        toast({ title: 'Translation saved.' })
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
        title: method === 'machine' ? 'Translate again with AI?' : 'Start over from a copy?',
        body: `This replaces the current ${languageName(locale)} translation${dirty ? ' and your unsaved changes' : ''}.`,
        confirmLabel: method === 'machine' ? 'Translate again' : 'Start over',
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
      title: `Delete the ${languageName(locale)} translation of V${number}?`,
      body: 'Version v' + number + ' itself stays. This cannot be undone.',
      confirmLabel: 'Delete translation',
      danger: true,
    })
    if (!ok) return
    void act(async () => {
      await deleteTranslation(cvId, number, locale)
      navigate(`/cvs/${cvId}`)
    })
  }

  async function onDiscard() {
    const ok = await dialog.confirm({ title: 'Discard changes?', body: 'The translation goes back to its last save.', confirmLabel: 'Discard' })
    if (!ok) return
    editorApi.current?.replace(saved)
  }

  if (loadError) return <p className="alert danger">{loadError}</p>
  if (!cv || !version || translation === undefined) return null

  const back = (
    <a
      className="button ghost icon"
      href={`/cvs/${cvId}`}
      aria-label={`Back to ${cv.title}`}
      title={cv.title}
      onClick={async (e) => {
        e.preventDefault()
        const leave =
          !dirty ||
          (await dialog.confirm({ title: 'Leave without saving?', body: 'Your changes to this translation are lost.', confirmLabel: 'Leave' }))
        if (leave) navigate(`/cvs/${cvId}`)
      }}
    >
      <ArrowLeft size={16} />
    </a>
  )
  const name = languageName(locale)

  if (locale === cv.primary_locale || !(locale in LANGUAGES)) {
    return (
      <div className="cv-page">
        <div className="cv-head">{back}</div>
        <p className="alert danger">
          {locale === cv.primary_locale ? `${name} is this CV's base language; edit it in the draft.` : `Unsupported language: ${locale}.`}
        </p>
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
              <b role="status">Translating V{number} to {name}…</b>
              <p className="muted">This usually takes about a minute; you can leave this page.</p>
            </>
          ) : (
            <>
              {status === 'failed' ? <WarningCircle size={20} className="danger-text" /> : <Translate size={20} className="muted" />}
              <b>{status === 'failed' ? `The AI translation to ${name} failed` : `V${number} has no ${name} translation yet`}</b>
              <p className="muted">
                {status === 'failed'
                  ? 'The AI service may be busy or out of quota. Try again later, or translate by hand.'
                  : 'Translations are made from saved versions; afterwards you edit them freely and save.'}
              </p>
              <div className="page-actions">
                {machine && (
                  <button type="button" className="primary" disabled={busy} onClick={() => onCreate('machine', status === 'failed')}>
                    <Sparkle size={16} />
                    {status === 'failed' ? 'Try AI translation again' : 'Translate with AI'}
                  </button>
                )}
                <button type="button" disabled={busy} onClick={() => onCreate('copy', status === 'failed')}>
                  <PencilSimple size={16} />
                  Translate by hand
                </button>
              </div>
            </>
          )}
        </div>
      </div>
    )
  }

  const problems = countProblems(diagnostics)
  return (
    <div className="cv-page">
      <div className="cv-head">
        {back}
        <h1>{cv.title}</h1>
        <span className="tag">v{number}</span>
        <span className="tag solid">{locale}</span>
        <span className="tag lower" title={translation.provider ? `Provider: ${translation.provider}` : undefined}>
          {translation.origin === 'machine' ? (
            <>
              <Sparkle size={10} />
              ai
            </>
          ) : (
            'by hand'
          )}
        </span>
        <span className={`status ${dirty ? 'unsaved' : 'saved'}`} role="status">
          {dirty ? 'Unsaved changes' : 'Saved'}
        </span>
        <span className="spacer" />
        <ExportMenu
          cvId={cvId}
          locale={locale}
          version={number}
          label="Export"
          before={async () => {
            if (dirty) toast({ kind: 'error', title: 'Save the translation before exporting it.' })
            return !dirty
          }}
        />
        <button
          type="button"
          className="primary"
          disabled={busy || !dirty || problems.errors > 0}
          title={problems.errors > 0 ? 'Fix the YAML errors first' : undefined}
          onClick={() => onSave()}
        >
          <Check size={16} />
          Save translation
        </button>
        <Menu
          className="icon"
          label="More actions"
          disabled={busy}
          trigger={<DotsThree size={16} weight="bold" />}
          items={[
            ...(machine
              ? [{ label: 'Translate again with AI…', icon: <Sparkle size={16} />, onSelect: () => void onCreate('machine', true) }]
              : []),
            { label: 'Start over from a copy…', icon: <Copy size={16} />, onSelect: () => void onCreate('copy', true) },
            { label: 'Discard changes…', icon: <ArrowCounterClockwise size={16} />, disabled: !dirty, onSelect: () => void onDiscard() },
            { separator: true },
            { label: 'Delete translation…', icon: <Trash size={16} />, danger: true, onSelect: () => void onDelete() },
          ]}
        />
      </div>
      {conflict !== null && (
        <div className="alert warning">
          <Warning size={16} />
          <span className="spacer">This translation was saved from another tab or device.</span>
          <button type="button" className="sm" onClick={() => void act(loadTranslation)}>
            Load theirs
          </button>
          <button type="button" className="sm" onClick={() => onSave(conflict)}>
            Keep mine
          </button>
        </div>
      )}
      <LanguageBar cvId={cvId} version={version} current={locale} primary={cv.primary_locale} />
      <div className="workspace">
        <section className="pane">
          <Tabs idBase={tabsId} label="Editor" tabs={EDITOR_TABS} value={leftTab} onChange={setLeftTab}>
            {leftTab === 'yaml' && (
              <EditorTools
                wrap={wrap}
                onWrap={toggleWrap}
                onFormat={() => {
                  const text = formatYaml(content)
                  if (text !== content) editorApi.current?.replace(text)
                }}
              />
            )}
          </Tabs>
          <div className="editor-host" hidden={leftTab !== 'yaml'} {...tabPanel(tabsId, 'yaml')}>
            <YamlEditor
              key={docKey}
              initial={initial ?? ''}
              wrap={wrap}
              onChange={onChange}
              diagnostics={diagnostics}
              label={`YAML (${locale})`}
              onReady={(api) => (editorApi.current = api)}
            />
          </div>
          {leftTab === 'form' && (
            <div className="tab-panel" {...tabPanel(tabsId, 'form')}>
              <FormView text={content} onChange={(t) => editorApi.current?.replace(t)} diagnostics={diagnostics} />
            </div>
          )}
          {showProblems && diagnostics.length > 0 && (
            <div className="problems-panel" role="region" aria-label="Problems">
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
                <b className="mono">{locale.toUpperCase()}</b> · YAML · {STATUS_TEXT[translation.translation_status] || `revision ${translation.revision}`}
              </span>
            )}
          </footer>
        </section>
        <section className="pane preview">
          <div className={`paper-scroll${preview.stale ? ' stale' : ''}`} tabIndex={0} role="region" aria-label="Preview">
            {preview.url ? (
              <img src={preview.url} alt={`${name} CV preview`} onLoad={preview.onLoad} />
            ) : (
              <p className="muted">Preparing preview…</p>
            )}
          </div>
          {preview.errors.length > 0 && <pre className="alert danger compile-errors">{preview.errors.join('\n')}</pre>}
        </section>
      </div>
    </div>
  )
}

/** The languages of one version: the base (back to the CV) and each translation. */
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
  return (
    <nav className="language-bar" aria-label={`Languages of V${version.number}`}>
      {version.locales.map((l) => {
        const href = l.locale === primary ? `/cvs/${cvId}` : `/cvs/${cvId}/versions/${version.number}/${l.locale}`
        const status = l.translation_status === 'pending' ? ' · translating' : l.translation_status === 'failed' ? ' · failed' : ''
        return (
          <a
            key={l.locale}
            href={href}
            className={`language-link${l.translation_status === 'failed' ? ' failed' : ''}`}
            aria-current={l.locale === current ? 'page' : undefined}
            onClick={(e) => {
              e.preventDefault()
              navigate(href)
            }}
          >
            <b className="mono">{l.locale.toUpperCase()}</b>
            {languageName(l.locale)}
            {l.locale === primary ? <span className="muted">base</span> : status && <span className="muted">{status.replace(' · ', '')}</span>}
          </a>
        )
      })}
    </nav>
  )
}
