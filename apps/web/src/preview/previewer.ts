import { createTypstRenderer } from '@myriaddreamin/typst.ts/renderer'
import rendererWasm from '@myriaddreamin/typst-ts-renderer/pkg/typst_ts_renderer_bg.wasm?url'
import type { CompileResponse } from './protocol'

export type PreviewResult =
  | { ok: true; svg: string; timings: { fonts: number; compile: number; svg: number } }
  | { ok: false; errors: string[] }

/** Main-thread side of the preview: compiles in a worker, renders SVG here. */
export class Previewer {
  private worker = new Worker(new URL('./typst.worker.ts', import.meta.url), { type: 'module' })
  private renderer = createTypstRenderer()
  private rendererReady = this.renderer.init({ getModule: () => rendererWasm })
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
    await this.rendererReady
    const t0 = performance.now()
    const vector = res.vector
    const svg = await this.renderer.runWithSession(async (session) => {
      this.renderer.manipulateData({ renderSession: session, action: 'reset', data: vector })
      return this.renderer.renderSvg({ renderSession: session })
    })
    return { ok: true, svg, timings: { ...res.timings, svg: performance.now() - t0 } }
  }

  dispose() {
    this.worker.terminate()
  }
}
