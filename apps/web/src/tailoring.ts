import type { JobDescription } from './api'
import type { useT } from './i18n/i18n'

/** The shortest description worth tailoring to (the API refuses shorter ones). */
export const MIN_DESCRIPTION = 80

/** Why a job application cannot be tailored yet, or null when it can. */
export function tailorBlocker(t: ReturnType<typeof useT>, j: JobDescription): string | null {
  if (j.version === null) return t.tailor.needsVersion
  if ((j.description?.trim().length ?? 0) < MIN_DESCRIPTION) return t.errors.DESCRIPTION_REQUIRED
  return null
}
