import { useCallback, useEffect, useRef, useState, type FormEvent } from 'react'
import {
  ApiError,
  createVersion,
  discardDraft,
  getCv,
  getDraft,
  renderTypst,
  restoreVersion,
  saveDraft,
  updateCv,
  type Cv,
  type Draft,
  type RenderDiagnostic,
} from './api'
import ExportMenu from './ExportMenu'
import HistoryPanel from './HistoryPanel'
import SharePanel from './SharePanel'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
import YamlEditor, { type EditorApi } from './editor/YamlEditor'
import FormView from './form/FormView'
import { Previewer } from './preview/previewer'
import { navigate } from './router'

const AUTOSAVE_MS = 1000
const PREVIEW_DEBOUNCE_MS = 400

type SaveState = 'saved' | 'pending' | 'saving' | 'conflict' | 'error'

const STATUS: Record<SaveState, string> = {
  saved: 'All changes saved',
  pending: 'Unsaved changes',
  saving: 'Saving…',
  conflict: 'Edited elsewhere',
  error: 'Save failed, retrying on next edit',
}

/** Per-stage preview timings in ms (ADR-004). `sinceEdit` includes the debounce. */
type Timings = { api: number; fonts: number; compile: number; svg: number; paint: number; total: number; sinceEdit: number }

const median = (xs: number[]) => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)] ?? 0
const ms = (n: number) => `${Math.round(n)} ms`

export default function CvPage({ id }: { id: string }) {
  const [cv, setCv] = useState<Cv | null>(null)
  const [initial, setInitial] = useState<string | null>(null)
  const [docKey, setDocKey] = useState(0)
  // Bumped on every edit so the autosave timer restarts after the last keystroke.
  const [editTick, setEditTick] = useState(0)
  const [state, setState] = useState<SaveState>('saved')
  const [loadError, setLoadError] = useState<string | null>(null)
  const [diagnostics, setDiagnostics] = useState<RenderDiagnostic[]>([])
  const [previewUrl, setPreviewUrl] = useState<string | null>(null)
  const [previewStale, setPreviewStale] = useState(false)
  const [previewErrors, setPreviewErrors] = useState<string[]>([])
  const [timings, setTimings] = useState<{ last: Timings; medianTotal: number; n: number } | null>(null)
  const [base, setBase] = useState<{ version: number | null; dirty: boolean }>({ version: null, dirty: true })
  const [tab, setTab] = useState<'preview' | 'history' | 'share'>('preview')
  const [leftTab, setLeftTab] = useState<'yaml' | 'form'>('yaml')
  const [showProblems, setShowProblems] = useState(false)
  // Mirrors the editor so the form view re-renders on every change.
  const [content, setContent] = useState('')
  const editorApi = useRef<EditorApi | null>(null)
  const [historyKey, setHistoryKey] = useState(0)
  const [versionMessage, setVersionMessage] = useState<string | null>(null)
  const [notice, setNotice] = useState<{ kind: 'info' | 'error'; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const revision = useRef(0)
  const latest = useRef('')
  const savedContent = useRef('')
  const saveTimer = useRef<number | undefined>(undefined)
  const previewTimer = useRef<number | undefined>(undefined)
  const previewer = useRef<Previewer | null>(null)
  const seq = useRef(0)
  const lastEdit = useRef(0)
  const history = useRef<number[]>([])
  const pendingPaint = useRef<{ seq: number; t0: number; editAt: number; partial: Omit<Timings, 'paint' | 'total' | 'sinceEdit'> } | null>(null)

  useEffect(() => {
    previewer.current = new Previewer()
    return () => previewer.current?.dispose()
  }, [])

  useEffect(() => () => {
    if (previewUrl) URL.revokeObjectURL(previewUrl)
  }, [previewUrl])

  const runPreview = useCallback(async function run() {
    const mine = ++seq.current
    const text = latest.current
    const editAt = lastEdit.current
    const t0 = performance.now()
    let res
    try {
      res = await renderTypst(text, mine)
    } catch (err) {
      if (mine !== seq.current) return
      if (err instanceof ApiError && err.code === 'RATE_LIMITED') {
        previewTimer.current = window.setTimeout(run, 1000)
      } else {
        setPreviewErrors([(err as Error).message])
        setPreviewStale(true)
      }
      return
    }
    if (mine !== seq.current) return
    setDiagnostics(res.diagnostics)
    if (res.typst === null) {
      setPreviewErrors([])
      setPreviewStale(true)
      return
    }
    const api = performance.now() - t0
    const out = await previewer.current!.render(res.typst)
    if (mine !== seq.current) return
    if (!out.ok) {
      if (out.errors[0] !== 'superseded') {
        setPreviewErrors(out.errors)
        setPreviewStale(true)
      }
      return
    }
    // Rendered as an <img>: scripts or links inside the SVG can never run.
    pendingPaint.current = { seq: mine, t0, editAt, partial: { api, ...out.timings } }
    setPreviewUrl(URL.createObjectURL(new Blob([out.svg], { type: 'image/svg+xml' })))
    setPreviewErrors([])
    setPreviewStale(false)
  }, [])

  function onPreviewLoad() {
    const p = pendingPaint.current
    if (!p || p.seq !== seq.current) return
    pendingPaint.current = null
    requestAnimationFrame(() => {
      const now = performance.now()
      const { api, fonts, compile, svg } = p.partial
      const total = now - p.t0
      const t: Timings = {
        ...p.partial,
        paint: total - api - fonts - compile - svg,
        total,
        sinceEdit: p.editAt ? now - p.editAt : total,
      }
      history.current = [...history.current.slice(-49), total]
      setTimings({ last: t, medianTotal: median(history.current), n: history.current.length })
      console.debug('preview timings', t)
    })
  }

  const schedulePreview = useCallback(() => {
    window.clearTimeout(previewTimer.current)
    previewTimer.current = window.setTimeout(runPreview, PREVIEW_DEBOUNCE_MS)
  }, [runPreview])

  /** Replaces the editor content with a draft from the server. */
  const applyDraft = useCallback(
    (d: Draft) => {
      revision.current = d.revision
      latest.current = d.content
      savedContent.current = d.content
      setInitial(d.content)
      setContent(d.content)
      setDocKey((k) => k + 1)
      setBase({ version: d.base_version, dirty: d.dirty })
      setState('saved')
      void runPreview()
    },
    [runPreview],
  )

  const load = useCallback(async () => {
    const c = await getCv(id)
    const d = await getDraft(c.id, c.primary_locale)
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
        const d = await saveDraft(cv.id, cv.primary_locale, text, ifRevision)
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

  async function onSaveVersion(e: FormEvent) {
    e.preventDefault()
    if (!cv || !versionMessage?.trim()) return
    setBusy(true)
    setNotice(null)
    try {
      if (!(await flush())) return
      const v = await createVersion(cv.id, cv.primary_locale, versionMessage, revision.current)
      setBase({ version: v.number, dirty: false })
      setCv({ ...cv, latest_version: v.number })
      setVersionMessage(null)
      setHistoryKey((k) => k + 1)
      setNotice({ kind: 'info', text: `Saved v${v.number}.` })
    } catch (err) {
      const text =
        err instanceof ApiError && err.code === 'CV_INVALID'
          ? 'Fix the errors in the YAML before saving a version.'
          : (err as Error).message
      setNotice({ kind: 'error', text })
    } finally {
      setBusy(false)
    }
  }

  async function replaceDraft(action: () => Promise<Draft>, done: string) {
    setBusy(true)
    setNotice(null)
    try {
      if (!(await flush())) return
      applyDraft(await action())
      setHistoryKey((k) => k + 1)
      setNotice({ kind: 'info', text: done })
    } catch (err) {
      setNotice({ kind: 'error', text: (err as Error).message })
    } finally {
      setBusy(false)
    }
  }

  function onRestore(n: number) {
    if (!cv || !confirm(`Replace the draft with v${n}? Your current draft is kept in history only if it was saved as a version.`)) return
    void replaceDraft(
      () => restoreVersion(cv.id, n, cv.primary_locale, revision.current),
      `Restored v${n} into the draft. Save a version to keep it.`,
    )
  }

  function onDiscard() {
    if (!cv || base.version === null || !confirm(`Discard all changes since v${base.version}?`)) return
    void replaceDraft(() => discardDraft(cv.id, cv.primary_locale, revision.current), `Draft reset to v${base.version}.`)
  }

  const draftText = useCallback(() => latest.current, [])

  const onChange = useCallback(
    (text: string) => {
      latest.current = text
      setContent(text)
      setBase((b) => (b.dirty ? b : { ...b, dirty: true }))
      lastEdit.current = performance.now()
      schedulePreview()
      setState((s) => (s === 'conflict' || s === 'saving' ? s : 'pending'))
      setEditTick((t) => t + 1)
    },
    [schedulePreview],
  )

  async function rename() {
    if (!cv) return
    const title = prompt('CV title', cv.title)?.trim()
    if (title && title !== cv.title) setCv(await updateCv(cv.id, { title }))
  }

  if (loadError) return <p className="alert">{loadError}</p>
  if (!cv || initial === null) return null

  const problems = countProblems(diagnostics)
  // Edits not yet autosaved count as changes too.
  const cleanVersion = base.version !== null && !base.dirty && state === 'saved' ? base.version : null

  return (
    <div className="cv-page">
      <div className="cv-head">
        <a
          href="/"
          onClick={(e) => {
            e.preventDefault()
            navigate('/')
          }}
        >
          ← Your CVs
        </a>
        <h1>{cv.title}</h1>
        <button type="button" onClick={rename}>
          Rename
        </button>
        <span className="base-info muted">
          {base.version === null ? 'no versions yet' : `v${base.version}${base.dirty ? ' + unsaved changes' : ''}`}
        </span>
        <span className={`save-state ${state}`} role="status">
          {STATUS[state]}
        </span>
        {/* Without changes since the latest version the draft is that version: export it by number. */}
        <ExportMenu
          cvId={cv.id}
          locale={cv.primary_locale}
          version={cleanVersion ?? 'draft'}
          label={cleanVersion === null ? 'Export draft' : `Export v${cleanVersion}`}
          before={async () => problems.errors === 0 && (await flush())}
        />
        {base.version !== null && base.dirty && (
          <button type="button" onClick={onDiscard} disabled={busy}>
            Discard changes
          </button>
        )}
        {versionMessage === null ? (
          <button
            type="button"
            className="primary"
            onClick={() => setVersionMessage('')}
            disabled={busy || !base.dirty || problems.errors > 0}
            title={problems.errors > 0 ? 'Fix the YAML errors first' : base.dirty ? undefined : 'No changes since the last version'}
          >
            Save version
          </button>
        ) : (
          <form className="version-form" onSubmit={onSaveVersion}>
            <input
              autoFocus
              aria-label="Version message"
              placeholder="What changed? e.g. Tailored for backend roles"
              maxLength={500}
              value={versionMessage}
              onChange={(e) => setVersionMessage(e.target.value)}
            />
            <button type="submit" className="primary" disabled={busy || !versionMessage.trim()}>
              Save v{(cv.latest_version ?? 0) + 1}
            </button>
            <button type="button" onClick={() => setVersionMessage(null)}>
              Cancel
            </button>
          </form>
        )}
      </div>
      {notice && (
        <p className={notice.kind === 'error' ? 'alert' : 'notice'} role="status">
          {notice.text}
        </p>
      )}
      {state === 'conflict' && (
        <div className="alert">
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
          <nav className="tabs" role="tablist">
            <button type="button" role="tab" aria-selected={leftTab === 'yaml'} onClick={() => setLeftTab('yaml')}>
              YAML
            </button>
            <button type="button" role="tab" aria-selected={leftTab === 'form'} onClick={() => setLeftTab('form')}>
              Form
            </button>
          </nav>
          {/* The editor stays mounted: it owns the document and its undo history. */}
          <div className="editor-host" hidden={leftTab !== 'yaml'}>
            <YamlEditor
              key={docKey}
              initial={initial}
              onChange={onChange}
              diagnostics={diagnostics}
              label={`YAML (${cv.primary_locale})`}
              onReady={(api) => (editorApi.current = api)}
            />
          </div>
          {leftTab === 'form' && (
            <FormView text={content} onChange={(t) => editorApi.current?.replace(t)} diagnostics={diagnostics} />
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
                {showProblems ? '▾' : '▸'} {problems.label}
                {problems.errors > 0 && ' — preview paused'}
              </button>
            ) : (
              <span className="muted">{cv.primary_locale} · YAML</span>
            )}
          </footer>
        </section>
        <section className="pane preview">
          <nav className="tabs" role="tablist">
            <button type="button" role="tab" aria-selected={tab === 'preview'} onClick={() => setTab('preview')}>
              Preview
            </button>
            <button
              type="button"
              role="tab"
              aria-selected={tab === 'history'}
              onClick={() => {
                setTab('history')
                setHistoryKey((k) => k + 1)
              }}
            >
              History{cv.latest_version ? ` (${cv.latest_version})` : ''}
            </button>
            <button type="button" role="tab" aria-selected={tab === 'share'} onClick={() => setTab('share')}>
              Share
            </button>
          </nav>
          {tab === 'share' && <SharePanel cvId={cv.id} locales={cv.locales} />}
          {tab === 'history' && (
            <HistoryPanel
              cvId={cv.id}
              locale={cv.primary_locale}
              draft={draftText}
              refreshKey={historyKey}
              draftSaved={state === 'saved'}
              onRestore={onRestore}
            />
          )}
          <div className={`paper-scroll${previewStale ? ' stale' : ''}`} hidden={tab !== 'preview'}>
            {previewUrl ? (
              <img src={previewUrl} alt="CV preview" onLoad={onPreviewLoad} />
            ) : (
              <p className="muted">Preparing preview…</p>
            )}
          </div>
          {tab === 'preview' && previewErrors.length > 0 && (
            <pre className="alert compile-errors">{previewErrors.join('\n')}</pre>
          )}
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
