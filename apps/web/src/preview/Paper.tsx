import { ArrowsInLineVertical, ArrowsOutLineHorizontal, MagnifyingGlassMinus, MagnifyingGlassPlus } from '@phosphor-icons/react'
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useT } from '../i18n/i18n'
import { PAGE_GAP } from './previewer'

const MIN = 0.25
const MAX = 4
const STEP = 1.25
const clamp = (z: number) => Math.min(MAX, Math.max(MIN, z))
/** The zoom tools fade after this long without the pointer, a touch or a key in the preview. */
const IDLE_MS = 2000

type Props = {
  url: string | null
  /** A page's height over its width; null until the first render. */
  pageRatio: number | null
  stale: boolean
  alt: string
  onLoad: () => void
}

/** Fit modes, as in a PDF viewer: the whole page, or the pane's width. null once zoomed by hand. */
type Fit = 'page' | 'width' | null

/**
 * The rendered CV, zoomable: buttons, + / - / 0 on the keyboard, a pinch on touch screens
 * and on trackpads (Ctrl + wheel). 100% fits the pane's width; the point under the
 * fingers or the pointer stays put while zooming. "Fit page" shows a whole page and keeps
 * doing so when the pane is resized.
 */
export default function Paper({ url, pageRatio, stale, alt, onLoad }: Props) {
  const t = useT()
  const scroller = useRef<HTMLDivElement>(null)
  const sheet = useRef<HTMLDivElement>(null)
  const [zoom, setZoom] = useState(1)
  // The latest zoom for event listeners, and the scroll position that keeps the focal
  // point in place, applied once the new size is laid out.
  const current = useRef(1)
  const anchor = useRef<{ left: number; top: number } | null>(null)

  const hide = () => {
    hidden.current = true
    setToolsShown(false)
  }
  // The zoom tools show while the preview is being used and fade when it is left alone;
  // kept while the pointer is over them (keyboard focus keeps them in the stylesheet).
  const [toolsShown, setToolsShown] = useState(true)
  const idle = useRef<number | undefined>(undefined)
  const overTools = useRef(false)
  // When hidden tools were brought back: a tap that reveals them must not also press one.
  const revealedAt = useRef(0)
  const hidden = useRef(false)
  const reveal = useCallback(() => {
    if (hidden.current) revealedAt.current = performance.now()
    hidden.current = false
    setToolsShown(true)
    window.clearTimeout(idle.current)
    if (!overTools.current) idle.current = window.setTimeout(hide, IDLE_MS)
  }, [])
  useEffect(() => {
    // Shown a moment on arrival (the initial state), so it is known to be there.
    idle.current = window.setTimeout(hide, IDLE_MS)
    return () => window.clearTimeout(idle.current)
  }, [])
  const [fit, setFit] = useState<Fit>('width')
  const fitRef = useRef<Fit>('width')
  const ratio = useRef(pageRatio)
  useEffect(() => {
    ratio.current = pageRatio
  }, [pageRatio])
  const chooseFit = (f: Fit) => {
    fitRef.current = f
    setFit(f)
  }

  /** Zooms to `next`, keeping the point at (fx, fy) in the scroller's box (its centre by default). */
  const zoomTo = useCallback((next: number, fx?: number, fy?: number) => {
    const el = scroller.current
    const z = clamp(next)
    if (!el || z === current.current) return
    const r = z / current.current
    const x = fx ?? el.clientWidth / 2
    const y = fy ?? el.clientHeight / 2
    anchor.current = { left: (el.scrollLeft + x) * r - x, top: (el.scrollTop + y) * r - y }
    current.current = z
    setZoom(z)
  }, [])

  useLayoutEffect(() => {
    const el = scroller.current
    if (el && anchor.current) {
      el.scrollLeft = anchor.current.left
      el.scrollTop = anchor.current.top
      anchor.current = null
    }
  }, [zoom])

  /** Zoomed by hand (buttons, keys, pinch, wheel): no fit mode any more. */
  const zoomBy = useCallback(
    (next: number, fx?: number, fy?: number) => {
      fitRef.current = null
      setFit(null)
      zoomTo(next, fx, fy)
    },
    [zoomTo],
  )

  /** The whole page in view, the one now at the middle of the pane brought to the top. */
  const fitPage = useCallback(() => {
    const el = scroller.current
    const r = ratio.current
    if (!el || !r) return
    const pad = parseFloat(getComputedStyle(el).paddingTop)
    const width = el.clientWidth - 2 * pad
    const z = clamp(Math.min(1, (el.clientHeight - 2 * pad) / (width * r)))
    const step = (zoomLevel: number) => width * zoomLevel * (r + PAGE_GAP) // one page and its gap
    const index = Math.max(0, Math.floor((el.scrollTop + el.clientHeight / 2 - pad) / step(current.current)))
    if (z === current.current) {
      // Same size: nothing to lay out, so scroll now.
      el.scrollLeft = 0
      el.scrollTop = index * step(z)
      return
    }
    anchor.current = { left: 0, top: index * step(z) }
    current.current = z
    setZoom(z)
  }, [])

  // "Fit page" follows the pane's size (a resized window, a rotated phone).
  useEffect(() => {
    const el = scroller.current
    if (!el) return
    const observer = new ResizeObserver(() => {
      if (fitRef.current === 'page') fitPage()
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [fitPage])

  // Pinch and Ctrl + wheel need listeners that can cancel the browser's own page zoom.
  useEffect(() => {
    const el = scroller.current
    if (!el) return
    const local = (x: number, y: number) => {
      const box = el.getBoundingClientRect()
      return { x: x - box.left, y: y - box.top }
    }
    let pinch: { distance: number; x: number; y: number; scale: number } | null = null
    const spread = (e: TouchEvent) => Math.hypot(e.touches[0].clientX - e.touches[1].clientX, e.touches[0].clientY - e.touches[1].clientY)

    const onTouchStart = (e: TouchEvent) => {
      reveal()
      if (e.touches.length !== 2) return
      const mid = local((e.touches[0].clientX + e.touches[1].clientX) / 2, (e.touches[0].clientY + e.touches[1].clientY) / 2)
      pinch = { distance: spread(e), ...mid, scale: 1 }
      const page = sheet.current
      if (page) page.style.transformOrigin = `${el.scrollLeft + mid.x - page.offsetLeft}px ${el.scrollTop + mid.y - page.offsetTop}px`
    }
    const onTouchMove = (e: TouchEvent) => {
      if (!pinch || e.touches.length !== 2) return
      e.preventDefault()
      // While the fingers move, only scale the drawing; the page is re-laid out at the end.
      pinch.scale = clamp((current.current * spread(e)) / pinch.distance) / current.current
      if (sheet.current) sheet.current.style.transform = `scale(${pinch.scale})`
    }
    const onTouchEnd = (e: TouchEvent) => {
      if (!pinch || e.touches.length >= 2) return
      if (sheet.current) sheet.current.style.transform = ''
      zoomBy(current.current * pinch.scale, pinch.x, pinch.y)
      pinch = null
    }
    const onWheel = (e: WheelEvent) => {
      if (!e.ctrlKey) return
      e.preventDefault()
      const at = local(e.clientX, e.clientY)
      // A trackpad pinch sends small deltas, a mouse wheel notch a large one: capped so a
      // notch is about one button press.
      const delta = Math.max(-50, Math.min(50, e.deltaY))
      zoomBy(current.current * Math.exp(-delta * 0.005), at.x, at.y)
    }
    // Safari's own pinch events: cancelled so the gesture zooms the CV, not the page.
    const stop = (e: Event) => e.preventDefault()

    el.addEventListener('touchstart', onTouchStart, { passive: true })
    el.addEventListener('touchmove', onTouchMove, { passive: false })
    el.addEventListener('touchend', onTouchEnd)
    el.addEventListener('touchcancel', onTouchEnd)
    el.addEventListener('wheel', onWheel, { passive: false })
    el.addEventListener('scroll', reveal, { passive: true })
    el.addEventListener('gesturestart', stop)
    el.addEventListener('gesturechange', stop)
    return () => {
      el.removeEventListener('touchstart', onTouchStart)
      el.removeEventListener('touchmove', onTouchMove)
      el.removeEventListener('touchend', onTouchEnd)
      el.removeEventListener('touchcancel', onTouchEnd)
      el.removeEventListener('wheel', onWheel)
      el.removeEventListener('scroll', reveal)
      el.removeEventListener('gesturestart', stop)
      el.removeEventListener('gesturechange', stop)
    }
  }, [zoomBy, reveal])

  function onKeyDown(e: KeyboardEvent) {
    reveal()
    if (e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === '+' || e.key === '=') zoomBy(current.current * STEP)
    else if (e.key === '-') zoomBy(current.current / STEP)
    else if (e.key === '0') fitWidth()
    else return
    e.preventDefault()
  }

  function fitWidth() {
    chooseFit('width')
    zoomTo(1)
  }

  const percent = `${Math.round(zoom * 100)}%`
  return (
    <div className="paper-view" onPointerMove={reveal} onPointerDown={reveal}>
      <div
        ref={scroller}
        className={`paper-scroll${stale ? ' stale' : ''}`}
        tabIndex={0}
        role="region"
        aria-label={t.common.previewRegion}
        onKeyDown={onKeyDown}
      >
        {url ? (
          <div ref={sheet} className="paper" style={{ width: `${zoom * 100}%` }}>
            <img src={url} alt={alt} onLoad={onLoad} />
          </div>
        ) : (
          <p className="muted">{t.common.preparingPreview}</p>
        )}
      </div>
      {url && (
        <div
          className={toolsShown ? 'zoom-tools' : 'zoom-tools faded'}
          onClickCapture={(e) => {
            if (performance.now() - revealedAt.current < 300) e.stopPropagation()
          }}
          role="group"
          aria-label={t.editor.zoom}
          onPointerEnter={(e) => {
            if (e.pointerType !== 'mouse') return
            overTools.current = true
            reveal()
          }}
          onPointerLeave={(e) => {
            if (e.pointerType !== 'mouse') return
            overTools.current = false
            reveal()
          }}
        >
          <button
            type="button"
            className="ghost sm icon"
            aria-label={t.editor.fitPage}
            title={t.editor.fitPage}
            aria-pressed={fit === 'page'}
            disabled={!pageRatio}
            onClick={() => {
              chooseFit('page')
              fitPage()
            }}
          >
            <ArrowsInLineVertical size={16} />
          </button>
          <button
            type="button"
            className="ghost sm icon"
            aria-label={t.editor.fitWidth}
            title={t.editor.fitWidth}
            aria-pressed={fit === 'width'}
            onClick={fitWidth}
          >
            <ArrowsOutLineHorizontal size={16} />
          </button>
          <span className="zoom-sep" aria-hidden="true" />
          <button
            type="button"
            className="ghost sm icon"
            aria-label={t.editor.zoomOut}
            title={t.editor.zoomOut}
            disabled={zoom <= MIN}
            onClick={() => zoomBy(current.current / STEP)}
          >
            <MagnifyingGlassMinus size={16} />
          </button>
          <output className="zoom-level" aria-label={t.editor.zoomLevel(percent)}>
            {percent}
          </output>
          <button
            type="button"
            className="ghost sm icon"
            aria-label={t.editor.zoomIn}
            title={t.editor.zoomIn}
            disabled={zoom >= MAX}
            onClick={() => zoomBy(current.current * STEP)}
          >
            <MagnifyingGlassPlus size={16} />
          </button>
        </div>
      )}
    </div>
  )
}
