import { createContext, useContext } from 'react'
import type { Me } from '../api'

export type Prefs = Pick<Me, 'editor_view' | 'yaml_wrap' | 'diff_view'>

export type PrefsApi = {
  prefs: Prefs
  /** Saves to the account; shown at once and put back if the save fails (which rejects). */
  setPrefs: (patch: Partial<Prefs>) => Promise<void>
}

export const PrefsContext = createContext<PrefsApi | null>(null)

/** Editor preferences kept on the account, the same on every device (PrefsProvider). */
export function usePrefs(): PrefsApi {
  const api = useContext(PrefsContext)
  if (!api) throw new Error('usePrefs outside PrefsProvider')
  return api
}
