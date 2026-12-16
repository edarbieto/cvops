import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, renderTypst, type RenderDiagnostic } from '../api'
import { errorText, useT } from '../i18n/i18n'
import { Previewer } from './previewer'

const PREVIEW_DEBOUNCE_MS = 400

/** Per-stage preview timings in ms (ADR-004). `sinceEdit` includes the debounce. */
export type Timings = { api: number; fonts: number; compile: number; svg: number; paint: number; total: number; sinceEdit: number }

const median = (xs: number[]) => [...xs].sort((a, b) => a - b)[Math.floor(xs.length / 2)] ?? 0

/**
 * Live preview of CV YAML: the API converts it to Typst, typst.ts compiles it in the
 * browser to an SVG shown as an <img>. `edit` debounces; `show` renders at once.
 */
export function usePreview() {
  const t = useT()
  // Read by the render loop, which outlives a render; kept current after each one.
  const messages = useRef(t)
  useEffect(() => {
    messages.current = t
  }, [t])
  const [diagnostics, setDiagnostics] = useState<RenderDiagnostic[]>([])
  const [url, setUrl] = useState<string | null>(null)
  /** A page's height over its width, read from the rendered SVG. */
  const [pageRatio, setPageRatio] = useState<number | null>(null)
  const [stale, setStale] = useState(false)
  const [errors, setErrors] = useState<string[]>([])
  const [timings, setTimings] = useState<{ last: Timings; medianTotal: number; n: number } | null>(null)

  const text = useRef('')
  const lastEdit = useRef(0)
  const timer = useRef<number | undefined>(undefined)
  const previewer = useRef<Previewer | null>(null)
  const seq = useRef(0)
  const history = useRef<number[]>([])
  const pendingPaint = useRef<{ seq: number; t0: number; editAt: number; partial: Omit<Timings, 'paint' | 'total' | 'sinceEdit'> } | null>(null)

  useEffect(() => {
    previewer.current = new Previewer()
    return () => {
      window.clearTimeout(timer.current)
      previewer.current?.dispose()
    }
  }, [])

  useEffect(() => () => {
    if (url) URL.revokeObjectURL(url)
  }, [url])

  const run = useCallback(async function run() {
    const mine = ++seq.current
    const content = text.current
    const editAt = lastEdit.current
    const t0 = performance.now()
    let res
    try {
      res = await renderTypst(content, mine)
    } catch (err) {
      if (mine !== seq.current) return
      if (err instanceof ApiError && err.code === 'RATE_LIMITED') {
        timer.current = window.setTimeout(run, 1000)
      } else if (!navigator.onLine) {
        // Offline (ADR-013): keep the last preview, dimmed, and render again on reconnect.
        setStale(true)
        window.addEventListener('online', () => mine === seq.current && run(), { once: true })
      } else {
        setErrors([errorText(messages.current, err)])
        setStale(true)
      }
      return
    }
    if (mine !== seq.current) return
    setDiagnostics(res.diagnostics)
    if (res.typst === null) {
      setErrors([])
      setStale(true)
      return
    }
    const api = performance.now() - t0
    const out = await previewer.current!.render(res.typst)
    if (mine !== seq.current) return
    if (!out.ok) {
      if (out.errors[0] !== 'superseded') {
        setErrors(out.errors)
        setStale(true)
      }
      return
    }
    // Rendered as an <img>: scripts or links inside the SVG can never run.
    pendingPaint.current = { seq: mine, t0, editAt, partial: { api, ...out.timings } }
    const page = /data-page-width="([\d.]+)" data-page-height="([\d.]+)"/.exec(out.svg)
    if (page) setPageRatio(Number(page[2]) / Number(page[1]))
    setUrl(URL.createObjectURL(new Blob([out.svg], { type: 'image/svg+xml' })))
    setErrors([])
    setStale(false)
  }, [])

  /** Renders `content` now (a document was loaded). */
  const show = useCallback(
    (content: string) => {
      window.clearTimeout(timer.current)
      text.current = content
      lastEdit.current = 0
      void run()
    },
    [run],
  )

  /** Renders `content` after the user pauses typing. */
  const edit = useCallback(
    (content: string) => {
      text.current = content
      lastEdit.current = performance.now()
      window.clearTimeout(timer.current)
      timer.current = window.setTimeout(run, PREVIEW_DEBOUNCE_MS)
    },
    [run],
  )

  /** For the preview <img>'s onLoad: records paint timings. */
  const onLoad = useCallback(() => {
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
  }, [])

  return { diagnostics, url, pageRatio, stale, errors, timings, show, edit, onLoad }
}
