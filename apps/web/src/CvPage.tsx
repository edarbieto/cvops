import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, getCv, getDraft, renderTypst, saveDraft, updateCv, type Cv, type RenderDiagnostic } from './api'
import YamlEditor from './editor/YamlEditor'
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

  const revision = useRef(0)
  const latest = useRef('')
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

  const load = useCallback(async () => {
    const c = await getCv(id)
    const d = await getDraft(c.id, c.primary_locale)
    revision.current = d.revision
    latest.current = d.content
    setCv(c)
    setInitial(d.content)
    setDocKey((k) => k + 1)
    setState('saved')
    void runPreview()
  }, [id, runPreview])

  useEffect(() => {
    // Data fetch on mount: state is only set after the requests resolve.
    // oxlint-disable-next-line react/set-state-in-effect
    load().catch((e: Error) => setLoadError(e.message))
  }, [load])

  const save = useCallback(
    async (text: string, ifRevision: number) => {
      if (!cv) return
      setState('saving')
      try {
        const d = await saveDraft(cv.id, cv.primary_locale, text, ifRevision)
        revision.current = d.revision
        setState(latest.current === text ? 'saved' : 'pending')
      } catch (err) {
        if (err instanceof ApiError && err.code === 'DRAFT_CONFLICT') {
          revision.current = Number(err.details.revision)
          setState('conflict')
        } else {
          setState('error')
        }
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

  const onChange = useCallback(
    (text: string) => {
      latest.current = text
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

  const errorCount = diagnostics.filter((d) => d.severity === 'error').length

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
        <span className={`save-state ${state}`} role="status">
          {STATUS[state]}
        </span>
      </div>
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
          <YamlEditor
            key={docKey}
            initial={initial}
            onChange={onChange}
            diagnostics={diagnostics}
            label={`YAML (${cv.primary_locale})`}
          />
          <footer className="pane-foot">
            {errorCount > 0 ? (
              <span className="bad">
                {errorCount} error{errorCount > 1 && 's'} — preview paused
              </span>
            ) : (
              <span className="muted">{cv.primary_locale} · YAML</span>
            )}
          </footer>
        </section>
        <section className="pane preview">
          <div className={`paper-scroll${previewStale ? ' stale' : ''}`}>
            {previewUrl ? (
              <img src={previewUrl} alt="CV preview" onLoad={onPreviewLoad} />
            ) : (
              <p className="muted">Preparing preview…</p>
            )}
          </div>
          {previewErrors.length > 0 && (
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
