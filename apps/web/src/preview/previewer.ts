import { createTypstRenderer } from '@myriaddreamin/typst.ts/renderer'
import rendererWasm from '@myriaddreamin/typst-ts-renderer/pkg/typst_ts_renderer_bg.wasm?url'
import type { CompileResponse } from './protocol'

export type PreviewResult =
  | { ok: true; svg: string; timings: { fonts: number; compile: number; svg: number } }
  | { ok: false; errors: string[] }

// One renderer per page: initializing the WASM module twice (e.g. React StrictMode
// mounting twice) swaps its memory under the first instance.
let shared: { renderer: ReturnType<typeof createTypstRenderer>; ready: Promise<void> } | null = null
function sharedRenderer() {
  if (!shared) {
    const renderer = createTypstRenderer()
    shared = { renderer, ready: renderer.init({ getModule: () => rendererWasm }) }
  }
  return shared
}

// The renderer is not re-entrant; SVG rendering runs one call at a time.
let renderQueue: Promise<unknown> = Promise.resolve()
function serialized<T>(fn: () => Promise<T>): Promise<T> {
  const run = renderQueue.then(fn, fn)
  renderQueue = run.catch(() => undefined)
  return run
}

/**
 * typst.ts embeds a text-selection <script> whose source is not valid XML (raw `&&`), so
 * browsers refuse the SVG as an image. Scripts never run inside <img> anyway, and the
 * selection layers it drives are invisible there.
 */
export function standaloneSvg(svg: string): string {
  return svg
    .replace(/<script\b[^>]*>[\s\S]*?<\/script>/g, '')
    // Invisible HTML text-selection layers: useless in an <img>, slower to rasterize.
    .replace(/<foreignObject\b[^>]*>[\s\S]*?<\/foreignObject>/g, '')
}

/** Main-thread side of the preview: compiles in a worker, renders SVG here. */
export class Previewer {
  private worker = new Worker(new URL('./typst.worker.ts', import.meta.url), { type: 'module' })
  private nextId = 0
  private waiting = new Map<number, (r: CompileResponse) => void>()

  constructor() {
    this.worker.onmessage = (e: MessageEvent<CompileResponse>) => {
      // Older requests the worker skipped never answer; resolve them as superseded.
      for (const [id, resolve] of this.waiting) {
        if (id < e.data.id) {
          resolve({ id, errors: ['superseded'], timings: { fonts: 0, compile: 0 } })
          this.waiting.delete(id)
        }
      }
      this.waiting.get(e.data.id)?.(e.data)
      this.waiting.delete(e.data.id)
    }
  }

  async render(typst: string): Promise<PreviewResult> {
    const id = ++this.nextId
    const res = await new Promise<CompileResponse>((resolve) => {
      this.waiting.set(id, resolve)
      this.worker.postMessage({ id, typst })
    })
    if (!res.vector) return { ok: false, errors: res.errors }
    const { renderer, ready } = sharedRenderer()
    await ready
    const vector = res.vector
    return serialized(async () => {
      const t0 = performance.now()
      const svg = await renderer.runWithSession(async (session) => {
        renderer.manipulateData({ renderSession: session, action: 'reset', data: vector })
        return renderer.renderSvg({ renderSession: session })
      })
      return { ok: true as const, svg: standaloneSvg(svg), timings: { ...res.timings, svg: performance.now() - t0 } }
    })
  }

  dispose() {
    this.worker.terminate()
  }
}
