/// <reference lib="webworker" />
// Compiles Typst source to typst.ts vector artifacts off the main thread (ADR-004).
import { CompileFormatEnum, createTypstCompiler, createTypstFontBuilder } from '@myriaddreamin/typst.ts/compiler'
import { disableDefaultFontAssets, withPackageRegistry } from '@myriaddreamin/typst.ts/options.init'
import compilerWasm from '@myriaddreamin/typst-ts-web-compiler/pkg/typst_ts_web_compiler_bg.wasm?url'
import { familiesIn } from './fonts'
import type { AssetManifest, CompileRequest, CompileResponse } from './protocol'

declare const self: DedicatedWorkerGlobalScope

const compiler = createTypstCompiler()
const fontBytes = new Map<string, Uint8Array>()
let manifest: AssetManifest
let loadedFamilies = ''

async function fetchBytes(path: string): Promise<Uint8Array> {
  const url = manifest.base_url + path.split('/').map(encodeURIComponent).join('/')
  const res = await fetch(url)
  if (!res.ok) throw new Error(`asset ${path}: HTTP ${res.status}`)
  return new Uint8Array(await res.arrayBuffer())
}

const ready = (async () => {
  const res = await fetch('/api/v1/assets/typst/manifest')
  if (!res.ok) throw new Error(`asset manifest: HTTP ${res.status}`)
  manifest = await res.json()
  const vendored = new Set(manifest.packages.map((p) => p.split('/').slice(0, 3).join('/')))
  await compiler.init({
    getModule: () => compilerWasm,
    beforeBuild: [
      // The compiler would otherwise download its default fonts from a public CDN; the
      // fonts a CV uses come from this server (ensureFonts), so nothing leaves the instance.
      disableDefaultFontAssets(),
      withPackageRegistry({
        resolve(spec) {
          const key = `${spec.namespace}/${spec.name}/${spec.version}`
          // Anything not vendored fails to resolve: the browser never downloads packages.
          return vendored.has(key) ? `/packages/${key}` : undefined
        },
      }),
    ],
  })
  const files = await Promise.all(manifest.packages.map(async (p) => [p, await fetchBytes(`packages/${p}`)] as const))
  for (const [path, bytes] of files) compiler.mapShadow(`/packages/${path}`, bytes)
})()

/** Loads the font families the document uses; rebuilds the resolver only when the set changes. */
async function ensureFonts(families: string[]) {
  const key = families.join('|')
  if (key === loadedFamilies) return
  const files = families.flatMap((family) => manifest.fonts[family].map((f) => `fonts/${family}/${f}`))
  await Promise.all(
    files.filter((f) => !fontBytes.has(f)).map(async (f) => fontBytes.set(f, await fetchBytes(f))),
  )
  const builder = createTypstFontBuilder()
  await builder.init({ getModule: () => compilerWasm })
  for (const f of files) await builder.addFontData(fontBytes.get(f)!)
  await builder.build(async (resolver) => compiler.setFonts(resolver))
  loadedFamilies = key
}

async function compile({ id, typst }: CompileRequest): Promise<CompileResponse> {
  await ready
  const t0 = performance.now()
  await ensureFonts(familiesIn(typst, manifest.fonts, manifest.icon_family))
  const t1 = performance.now()
  compiler.addSource('/main.typ', typst)
  const out = await compiler.compile({ mainFilePath: '/main.typ', format: CompileFormatEnum.vector, diagnostics: 'full' })
  const timings = { fonts: t1 - t0, compile: performance.now() - t1 }
  const errors = (out.diagnostics ?? [])
    .filter((d) => d.severity === 'error' || !out.result)
    .map((d) => d.message)
  return { id, vector: out.result, errors, timings }
}

// Latest request wins: requests queued behind a running compile are dropped.
let next: CompileRequest | null = null
let running = false

async function drain() {
  running = true
  while (next) {
    const req = next
    next = null
    let res: CompileResponse
    try {
      res = await compile(req)
    } catch (err) {
      res = { id: req.id, errors: [String(err)], timings: { fonts: 0, compile: 0 } }
    }
    self.postMessage(res, res.vector ? [res.vector.buffer] : [])
  }
  running = false
}

self.onmessage = (e: MessageEvent<CompileRequest>) => {
  next = e.data
  if (!running) void drain()
}
