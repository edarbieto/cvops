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
}
