/** Messages between the preview pane and the Typst compiler worker. */

export type CompileRequest = { id: number; typst: string }

export type CompileResponse = {
  id: number
  /** typst.ts vector artifact, ready for the renderer; absent when compilation failed. */
  vector?: Uint8Array
  errors: string[]
  timings: { fonts: number; compile: number }
}

export type AssetManifest = {
  engine_version: string
  packages: string[]
  fonts: Record<string, string[]>
  icon_family: string
  base_url: string
  /** JSON schema of rendercv for the YAML editor, a file under base_url. */
  schema?: string
  /** Licenses of the packages and fonts above: notice files under base_url. */
  licenses?: { kind: 'typst-package' | 'font'; name: string; version?: string; files: string[] }[]
  /** rendercv themes a CV can use (design.theme); pictures of each are under /themes/. */
  themes?: string[]
}
