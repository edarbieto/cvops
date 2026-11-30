// Copies spike inputs into public/assets (git-ignored) and writes a manifest.
// Usage: node prepare-assets.mjs <OUT_DIR from bench_engine.py> <rendercv_fonts dir>
import { cpSync, mkdirSync, readdirSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'

const [outDir, fontsDir] = process.argv.slice(2)
const dest = 'public/assets'
rmSync(dest, { recursive: true, force: true })
mkdirSync(dest, { recursive: true })

cpSync(join(outDir, 'cv.typ'), join(dest, 'cv.typ'))
cpSync(join(outDir, 'package'), join(dest, 'packages'), { recursive: true })

const fonts = []
for (const family of ['Source Sans 3', 'Font Awesome 7']) {
  for (const f of readdirSync(join(fontsDir, family)).filter((n) => /\.(ttf|otf)$/.test(n))) {
    const name = f.replaceAll(' ', '_')
    cpSync(join(fontsDir, family, f), join(dest, 'fonts', name))
    fonts.push(`fonts/${name}`)
  }
}

const packages = []
for (const f of readdirSync(join(dest, 'packages'), { recursive: true })) {
  if (statSync(join(dest, 'packages', f)).isFile()) packages.push(f)
}

writeFileSync(join(dest, 'manifest.json'), JSON.stringify({ fonts, packages }, null, 2))
console.log(`fonts: ${fonts.length}, package files: ${packages.length}`)
