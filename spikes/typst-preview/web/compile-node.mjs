// Spike: does typst.ts (web compiler WASM) compile the Typst source rendercv generates?
// Usage: node compile-node.mjs <OUT_DIR from bench_engine.py> <rendercv_fonts dir>
import { readFileSync, readdirSync, statSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { createRequire } from 'node:module'
import { CompileFormatEnum, createTypstCompiler } from '@myriaddreamin/typst.ts/compiler'
import { loadFonts, withPackageRegistry } from '@myriaddreamin/typst.ts/options.init'

const [outDir, fontsDir] = process.argv.slice(2)
const require = createRequire(import.meta.url)
const wasmPath = require.resolve('@myriaddreamin/typst-ts-web-compiler/pkg/typst_ts_web_compiler_bg.wasm')

const fontFiles = ['Source Sans 3', 'Font Awesome 7'].flatMap((family) =>
  readdirSync(join(fontsDir, family))
    .filter((f) => /\.(ttf|otf)$/.test(f))
    .map((f) => new Uint8Array(readFileSync(join(fontsDir, family, f)))),
)

// Vendored packages: <outDir>/package/<namespace>/<name>/<version>/** are mounted at /packages/...
const pkgBase = join(outDir, 'package')
const vendored = new Set()
for (const ns of readdirSync(pkgBase)) {
  for (const name of readdirSync(join(pkgBase, ns))) {
    for (const version of readdirSync(join(pkgBase, ns, name))) vendored.add(`${ns}/${name}/${version}`)
  }
}

const compiler = createTypstCompiler()
let t = performance.now()
await compiler.init({
  getModule: () => ({ module_or_path: readFileSync(wasmPath) }),
  beforeBuild: [
    loadFonts(fontFiles, { assets: false }),
    withPackageRegistry({
      resolve(spec) {
        const key = `${spec.namespace}/${spec.name}/${spec.version}`
        return vendored.has(key) ? `/packages/${key}` : undefined
      },
    }),
  ],
})
console.log(`init (wasm + ${fontFiles.length} fonts): ${(performance.now() - t).toFixed(0)} ms`)

for (const key of vendored) {
  for (const f of readdirSync(join(pkgBase, key), { recursive: true })) {
    const full = join(pkgBase, key, f)
    if (statSync(full).isFile()) compiler.mapShadow(`/packages/${key}/${f}`, new Uint8Array(readFileSync(full)))
  }
}
console.log(`vendored packages: ${[...vendored].join(', ')}`)
const source = readFileSync(join(outDir, 'cv.typ'), 'utf8')

const times = []
let result
for (let i = 0; i < 12; i++) {
  compiler.addSource('/main.typ', source.replaceAll('Jane Doe', `Jane Doe ${i}`))
  t = performance.now()
  result = await compiler.compile({ mainFilePath: '/main.typ', format: CompileFormatEnum.pdf, diagnostics: 'full' })
  times.push(performance.now() - t)
}
const warm = times.slice(2).sort((a, b) => a - b)
console.log(`compile -> pdf: first ${times[0].toFixed(0)} ms, warm median ${warm[warm.length >> 1].toFixed(1)} ms`)

if (result.diagnostics?.length) console.log('diagnostics:', JSON.stringify(result.diagnostics, null, 2))
if (!result.result) {
  console.error('FAILED: no artifact produced')
  process.exit(1)
}
writeFileSync(join(outDir, 'from-wasm.pdf'), result.result)
console.log(`OK: ${result.result.length} bytes -> ${join(outDir, 'from-wasm.pdf')}`)
