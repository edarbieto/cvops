/**
 * The version a CV's draft was last restored from, kept in this browser only (per CV), so
 * the save dialog can offer to save over it. Forgotten once the draft is saved, discarded,
 * or that version is deleted.
 */
const key = (cvId: string) => `cvops.restored.${cvId}`

export function restoredFrom(cvId: string): number | null {
  try {
    const n = Number(localStorage.getItem(key(cvId)))
    return Number.isInteger(n) && n > 0 ? n : null
  } catch {
    return null // storage blocked
  }
}

export function rememberRestore(cvId: string, n: number): void {
  try {
    localStorage.setItem(key(cvId), String(n))
  } catch {
    // storage blocked: the dialog defaults to a new version
  }
}

export function forgetRestore(cvId: string): void {
  try {
    localStorage.removeItem(key(cvId))
  } catch {
    // storage blocked
  }
}
