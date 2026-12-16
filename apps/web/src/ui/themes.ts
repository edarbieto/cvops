import { useEffect, useState } from 'react'
import type { AssetManifest } from '../preview/protocol'

/** Display names of rendercv's built-in themes; others show their own name. */
const LABELS: Record<string, string> = {
  classic: 'Classic',
  harvard: 'Harvard',
  engineeringresumes: 'Engineering Resumes',
  engineeringclassic: 'Engineering Classic',
  sb2nov: 'sb2nov',
  moderncv: 'ModernCV',
  ember: 'Ember',
  ink: 'Ink',
  opal: 'Opal',
}

export const themeLabel = (theme: string) => LABELS[theme] ?? theme

let themesPromise: Promise<string[]> | null = null

/** The engine's themes (from the asset manifest), once per page load; null while loading. */
export function useThemes(): string[] | null {
  const [themes, setThemes] = useState<string[] | null>(null)
  useEffect(() => {
    themesPromise ??= fetch('/api/v1/assets/typst/manifest')
      .then((res) => (res.ok ? (res.json() as Promise<AssetManifest>) : Promise.reject(new Error(String(res.status)))))
      .then((m) => (m.themes?.length ? m.themes : ['classic']))
      .catch(() => {
        themesPromise = null
        return ['classic']
      })
    let live = true
    void themesPromise.then((t) => live && setThemes(t))
    return () => {
      live = false
    }
  }, [])
  return themes
}
