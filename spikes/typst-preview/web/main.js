import { CompileFormatEnum, createTypstCompiler } from '@myriaddreamin/typst.ts/compiler'
import { createTypstRenderer } from '@myriaddreamin/typst.ts/renderer'
import { loadFonts, withPackageRegistry } from '@myriaddreamin/typst.ts/options.init'
import compilerWasm from '@myriaddreamin/typst-ts-web-compiler/pkg/typst_ts_web_compiler_bg.wasm?url'
import rendererWasm from '@myriaddreamin/typst-ts-renderer/pkg/typst_ts_renderer_bg.wasm?url'

const logEl = document.getElementById('log')
const preview = document.getElementById('preview')
const log = (line) => {
  logEl.textContent += `\n${line}`
  console.log(line)
}
logEl.textContent = ''

const bytes = async (url) => new Uint8Array(await (await fetch(url)).arrayBuffer())
const ms = (start) => `${(performance.now() - start).toFixed(1)} ms`

let t = performance.now()
const manifest = await (await fetch('/assets/manifest.json')).json()
const fonts = await Promise.all(manifest.fonts.map((f) => bytes(`/assets/${f}`)))
const template = await (await fetch('/assets/cv.typ')).text()
log(`fetched assets: ${ms(t)}`)

const vendored = new Set(manifest.packages.map((p) => p.split('/').slice(0, 3).join('/')))
const compiler = createTypstCompiler()
const renderer = createTypstRenderer()
t = performance.now()
await Promise.all([
  compiler.init({
    getModule: () => compilerWasm,
    beforeBuild: [
      loadFonts(fonts, { assets: false }),
      withPackageRegistry({
        resolve(spec) {
          const key = `${spec.namespace}/${spec.name}/${spec.version}`
          return vendored.has(key) ? `/packages/${key}` : undefined
        },
      }),
    ],
  }),
  renderer.init({ getModule: () => rendererWasm }),
])
for (const p of manifest.packages) compiler.mapShadow(`/packages/${p}`, await bytes(`/assets/packages/${p}`))
log(`init compiler + renderer (incl. wasm download): ${ms(t)}`)

async function render(name) {
  const t0 = performance.now()
  compiler.addSource('/main.typ', template.replaceAll('Jane Doe', name))
  const out = await compiler.compile({ mainFilePath: '/main.typ', format: CompileFormatEnum.vector, diagnostics: 'full' })
  const t1 = performance.now()
  if (!out.result) {
    log(`errors: ${JSON.stringify(out.diagnostics)}`)
    return null
  }
  const svg = await renderer.runWithSession(async (session) => {
    renderer.manipulateData({ renderSession: session, action: 'reset', data: out.result })
    return renderer.renderSvg({ renderSession: session })
  })
  preview.innerHTML = svg
  const t2 = performance.now()
  return { compile: t1 - t0, render: t2 - t1, total: t2 - t0 }
}

const first = await render(document.getElementById('name').value)
log(`first render: compile ${first.compile.toFixed(1)} ms, svg ${first.render.toFixed(1)} ms`)

let seq = 0
document.getElementById('name').addEventListener('input', async (e) => {
  const mine = ++seq
  const r = await render(e.target.value || ' ')
  if (r && mine === seq) log(`edit: compile ${r.compile.toFixed(1)} ms, svg ${r.render.toFixed(1)} ms`)
})

document.getElementById('bench').addEventListener('click', async () => {
  const totals = []
  for (let i = 0; i < 20; i++) totals.push((await render(`Jane Doe ${i}`)).total)
  totals.sort((a, b) => a - b)
  log(`bench x20: median ${totals[10].toFixed(1)} ms, p95 ${totals[18].toFixed(1)} ms, max ${totals[19].toFixed(1)} ms`)
})

window.__spikeReady = true
