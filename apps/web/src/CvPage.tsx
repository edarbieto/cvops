import {
  ArrowCounterClockwise,
  ArrowLeft,
  Check,
  ClockCounterClockwise,
  DotsThree,
  Eye,
  LinkSimple,
  PencilSimple,
} from '@phosphor-icons/react'
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import {
  ApiError,
  createVersion,
  discardDraft,
  getCv,
  getDraft,
  restoreVersion,
  saveDraft,
  updateCv,
  type Cv,
  type Draft,
} from './api'
import ExportMenu from './ExportMenu'
import HistoryPanel from './HistoryPanel'
import SharePanel from './SharePanel'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
import EditorTools from './editor/EditorTools'
import { useWrap } from './editor/wrap'
import { formatYaml } from './form/yamlEdit'
import YamlEditor, { type EditorApi } from './editor/YamlEditor'
import FormView from './form/FormView'
import { usePreview } from './preview/usePreview'
import { navigate } from './router'
import { useDialog } from './ui/dialogs'
import Menu from './ui/Menu'
import Tabs from './ui/Tabs'
import { tabPanel } from './ui/tabPanel'
import { EDITOR_TABS } from './editor/tabs'
import { useToast } from './ui/toasts'

const AUTOSAVE_MS = 1000

type SaveState = 'saved' | 'pending' | 'saving' | 'conflict' | 'error'

const STATUS: Record<SaveState, [string, string]> = {
  saved: ['saved', 'Saved'],
  pending: ['unsaved', 'Unsaved changes'],
  saving: ['saving', 'Saving…'],
  conflict: ['conflict', 'Edited elsewhere'],
  error: ['failed', 'Save failed, retrying on next edit'],
}

const ms = (n: number) => `${Math.round(n)} ms`

export default function CvPage({ id }: { id: string }) {
  const toast = useToast()
  const dialog = useDialog()
  const [cv, setCv] = useState<Cv | null>(null)
  const [initial, setInitial] = useState<string | null>(null)
  const [docKey, setDocKey] = useState(0)
  // Bumped on every edit so the autosave timer restarts after the last keystroke.
  const [editTick, setEditTick] = useState(0)
  const [state, setState] = useState<SaveState>('saved')
  const [loadError, setLoadError] = useState<string | null>(null)
  const preview = usePreview()
  const { diagnostics, timings, show: showPreview, edit: editPreview } = preview
  const [base, setBase] = useState<{ version: number | null; dirty: boolean }>({ version: null, dirty: true })
  const [tab, setTab] = useState<'preview' | 'history' | 'share'>('preview')
  const [leftTab, setLeftTab] = useState<'yaml' | 'form'>('yaml')
  const tabsId = useId()
  const cvTitle = cv?.title
  useEffect(() => {
    if (cvTitle) document.title = `${cvTitle} · CVOps`
  }, [cvTitle])
  const [showProblems, setShowProblems] = useState(false)
  // Mirrors the editor so the form view re-renders on every change.
  const [content, setContent] = useState('')
  const editorApi = useRef<EditorApi | null>(null)
  const [wrap, toggleWrap] = useWrap()
  const [historyKey, setHistoryKey] = useState(0)
  const [busy, setBusy] = useState(false)

  const revision = useRef(0)
  const latest = useRef('')
  const savedContent = useRef('')
  const saveTimer = useRef<number | undefined>(undefined)

  /** Replaces the editor content with a draft from the server. */
  const applyDraft = useCallback(
    (d: Draft) => {
      // Content enters the editor in canonical layout; a changed layout is autosaved.
      const text = formatYaml(d.content)
      revision.current = d.revision
      latest.current = text
      savedContent.current = d.content
      setInitial(text)
      setContent(text)
      setDocKey((k) => k + 1)
      setBase({ version: d.base_version, dirty: d.dirty })
      setState(text === d.content ? 'saved' : 'pending')
      showPreview(text)
    },
    [showPreview],
  )

  const load = useCallback(async () => {
    const c = await getCv(id)
    const d = await getDraft(c.id)
    setCv(c)
    applyDraft(d)
  }, [id, applyDraft])

  useEffect(() => {
    // Data fetch on mount: state is only set after the requests resolve.
    // oxlint-disable-next-line react/set-state-in-effect
    load().catch((e: Error) => setLoadError(e.message))
  }, [load])

  const save = useCallback(
    async (text: string, ifRevision: number): Promise<boolean> => {
      if (!cv) return false
      setState('saving')
      try {
        const d = await saveDraft(cv.id, text, ifRevision)
        revision.current = d.revision
        savedContent.current = text
        setBase({ version: d.base_version, dirty: d.dirty })
        setState(latest.current === text ? 'saved' : 'pending')
        return true
      } catch (err) {
        if (err instanceof ApiError && err.code === 'DRAFT_CONFLICT') {
          revision.current = Number(err.details.revision)
          setState('conflict')
        } else {
          setState('error')
        }
        return false
      }
    },
    [cv],
  )

  // Debounced autosave, one request at a time; paused while a conflict is unresolved.
  useEffect(() => {
    if (state !== 'pending') return
    saveTimer.current = window.setTimeout(() => save(latest.current, revision.current), AUTOSAVE_MS)
    return () => window.clearTimeout(saveTimer.current)
  }, [state, save, editTick])

  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (state !== 'saved') e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [state])

  /** Persists pending edits now; version actions always work on the saved draft. */
  async function flush(): Promise<boolean> {
    window.clearTimeout(saveTimer.current)
    if (state === 'conflict') return false
    if (latest.current === savedContent.current) return true
    return save(latest.current, revision.current)
  }

  async function onSaveVersion() {
    if (!cv) return
    const versionMessage = await dialog.prompt({
      title: `Save version ${(cv.latest_version ?? 0) + 1}`,
      label: 'What changed?',
      placeholder: 'e.g. Tailored for backend roles',
      confirmLabel: 'Save version',
      maxLength: 500,
    })
    if (!versionMessage) return
    setBusy(true)
    try {
      format()
      if (!(await flush())) return
      const v = await createVersion(cv.id, versionMessage, revision.current)
      setBase({ version: v.number, dirty: false })
      setCv({ ...cv, latest_version: v.number })
      setHistoryKey((k) => k + 1)
      toast({ title: `Version ${v.number} saved`, description: versionMessage })
    } catch (err) {
      const text =
        err instanceof ApiError && err.code === 'CV_INVALID'
          ? 'Fix the errors in the YAML before saving a version.'
          : (err as Error).message
      toast({ kind: 'error', title: 'Version not saved', description: text })
    } finally {
      setBusy(false)
    }
  }

  async function replaceDraft(action: () => Promise<Draft>, done: string) {
    setBusy(true)
    try {
      if (!(await flush())) return
      applyDraft(await action())
      setHistoryKey((k) => k + 1)
      toast({ title: done })
    } catch (err) {
      toast({ kind: 'error', title: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }

  async function onRestore(n: number) {
    if (!cv) return
    const ok = await dialog.confirm({
      title: `Restore V${n} into the draft?`,
      body: 'The draft is replaced. Unsaved edits are kept only if you saved them as a version.',
      confirmLabel: `Restore V${n}`,
    })
    if (!ok) return
    void replaceDraft(
      () => restoreVersion(cv.id, n, revision.current),
      `Restored V${n} into the draft. Save a version to keep it.`,
    )
  }

  async function onDiscard() {
    if (!cv || base.version === null) return
    const ok = await dialog.confirm({
      title: 'Discard changes?',
      body: `The draft goes back to V${base.version}. Your unsaved edits are lost.`,
      confirmLabel: 'Discard',
    })
    if (!ok) return
    void replaceDraft(() => discardDraft(cv.id, revision.current), `Draft reset to V${base.version}.`)
  }

  const draftText = useCallback(() => latest.current, [])

  /** Rewrites the editor text in canonical layout (undoable). */
  function format() {
    const text = formatYaml(latest.current)
    if (text !== latest.current) editorApi.current?.replace(text)
  }

  const onChange = useCallback(
    (text: string) => {
      latest.current = text
      setContent(text)
      setBase((b) => (b.dirty ? b : { ...b, dirty: true }))
      editPreview(text)
      setState((s) => (s === 'conflict' || s === 'saving' ? s : 'pending'))
      setEditTick((t) => t + 1)
    },
    [editPreview],
  )

  async function rename() {
    if (!cv) return
    const title = await dialog.prompt({ title: 'Rename CV', label: 'Title', initial: cv.title, confirmLabel: 'Rename', maxLength: 200 })
    if (title && title !== cv.title) setCv(await updateCv(cv.id, { title }))
  }

  if (loadError) return <p className="alert danger">{loadError}</p>
  if (!cv || initial === null) return null

  const problems = countProblems(diagnostics)
  // Edits not yet autosaved count as changes too.
  const cleanVersion = base.version !== null && !base.dirty && state === 'saved' ? base.version : null

  return (
    <div className="cv-page">
      <div className="cv-head">
        <button type="button" className="ghost icon" aria-label="Back to your CVs" title="Your CVs" onClick={() => navigate('/')}>
          <ArrowLeft size={16} />
        </button>
        <h1>{cv.title}</h1>
        {base.version === null ? (
          <span className="tag dashed lower">no versions</span>
        ) : base.dirty ? (
          <span className="tag dashed" title={`Draft: changed since V${base.version}`}>
            Draft
          </span>
        ) : (
          <span className="tag" title="The draft matches this version">
            V{base.version}
          </span>
        )}
        <span className={`status ${STATUS[state][0]}`} role="status">
          {STATUS[state][1]}
        </span>
        <span className="spacer" />
        {/* Without changes since the latest version the draft is that version: export it by number. */}
        <ExportMenu
          cvId={cv.id}
          locale={cv.primary_locale}
          version={cleanVersion ?? 'draft'}
          before={async () => problems.errors === 0 && (await flush())}
        />
        <button
          type="button"
          className="primary"
          onClick={() => void onSaveVersion()}
          disabled={busy || !base.dirty || problems.errors > 0}
          title={problems.errors > 0 ? 'Fix the YAML errors first' : base.dirty ? undefined : 'No changes since the last version'}
        >
          <Check size={16} />
          Save version
        </button>
        <Menu
          className="icon"
          label="More actions"
          trigger={<DotsThree size={16} weight="bold" />}
          items={[
            { label: 'Rename…', icon: <PencilSimple size={16} />, onSelect: () => void rename() },
            {
              label: 'Discard changes…',
              icon: <ArrowCounterClockwise size={16} />,
              disabled: busy || base.version === null || !base.dirty,
              onSelect: () => void onDiscard(),
            },
          ]}
        />
      </div>
      {state === 'conflict' && (
        <div className="alert warning">
          This draft was saved from another tab or device.{' '}
          <button type="button" onClick={() => load()}>
            Load theirs (discard mine)
          </button>{' '}
          <button type="button" onClick={() => save(latest.current, revision.current)}>
            Keep mine (overwrite)
          </button>
        </div>
      )}
      <div className="workspace">
        <section className="pane">
          <Tabs idBase={tabsId} label="Editor" tabs={EDITOR_TABS} value={leftTab} onChange={setLeftTab}>
            {leftTab === 'yaml' && <EditorTools wrap={wrap} onWrap={toggleWrap} onFormat={format} />}
          </Tabs>
          {/* The editor stays mounted: it owns the document and its undo history. */}
          <div className="editor-host" hidden={leftTab !== 'yaml'} {...tabPanel(tabsId, 'yaml')}>
            <YamlEditor
              key={docKey}
              initial={initial}
              wrap={wrap}
              onChange={onChange}
              diagnostics={diagnostics}
              label={`YAML (${cv.primary_locale})`}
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
                  // The editor host is hidden while the form tab is shown; jump once it is visible.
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
                {problems.errors > 0 && ' — preview paused'}
              </button>
            ) : (
              <span className="muted">
                <b className="mono">{cv.primary_locale.toUpperCase()}</b> · YAML
              </span>
            )}
          </footer>
        </section>
        <section className="pane preview">
          <Tabs
            idBase={tabsId}
            label="Output"
            tabs={[
              {
                id: 'preview',
                label: (
                  <>
                    <Eye size={16} />
                    Preview
                  </>
                ),
              },
              {
                id: 'history',
                label: (
                  <>
                    <ClockCounterClockwise size={16} />
                    History
                    {cv.latest_version ? <span className="count">{cv.latest_version}</span> : null}
                  </>
                ),
              },
              {
                id: 'share',
                label: (
                  <>
                    <LinkSimple size={16} />
                    Share
                  </>
                ),
              },
            ]}
            value={tab}
            onChange={(t) => {
              setTab(t)
              if (t === 'history') setHistoryKey((k) => k + 1)
            }}
          />
          {tab === 'share' && (
            <div className="tab-panel" {...tabPanel(tabsId, 'share')}>
              <SharePanel cvId={cv.id} locales={cv.locales} />
            </div>
          )}
          {tab === 'history' && (
            <div className="tab-panel" {...tabPanel(tabsId, 'history')}>
              <HistoryPanel
                cvId={cv.id}
                locale={cv.primary_locale}
                draft={draftText}
                refreshKey={historyKey}
                draftSaved={state === 'saved'}
                onRestore={onRestore}
              />
            </div>
          )}
          <div className="tab-panel" hidden={tab !== 'preview'} {...tabPanel(tabsId, 'preview')}>
            <div className={`paper-scroll${preview.stale ? ' stale' : ''}`} tabIndex={0} role="region" aria-label="Preview">
              {preview.url ? (
                <img src={preview.url} alt="CV preview" onLoad={preview.onLoad} />
              ) : (
                <p className="muted">Preparing preview…</p>
              )}
            </div>
            {preview.errors.length > 0 && <pre className="alert danger compile-errors">{preview.errors.join('\n')}</pre>}
          </div>
          <footer className="pane-foot muted" title="api: YAML→Typst on the server · fonts · compile: Typst in the browser · svg · paint">
            {timings
              ? `preview ${ms(timings.last.total)} (api ${ms(timings.last.api)} · fonts ${ms(timings.last.fonts)} · compile ${ms(timings.last.compile)} · svg ${ms(timings.last.svg)} · paint ${ms(timings.last.paint)}) · median ${ms(timings.medianTotal)} over ${timings.n}`
              : 'preview'}
          </footer>
        </section>
      </div>
    </div>
  )
}
