export type Instance = {
  /** Languages a CV can be written or translated in. */
  locales: string[]
  translation: { enabled: boolean }
  /** AI assistance beyond translation (import from PDF or image), ADR-014. */
  ai: { enabled: boolean }
  providers: string[]
  signup_mode: 'open' | 'allowlist' | 'closed'
  version: string
  /** This instance's source code (AGPL-3.0 §13). */
  source_url: string
  /** How to reach the operator (an email address or a URL); empty when not set. */
  contact: string
}

export type Me = {
  id: string
  email: string
  display_name: string
  avatar_url: string
  /** Interface language chosen on the account page; null follows the browser (ADR-012). */
  ui_locale: string | null
  /** The view a CV opens in. */
  editor_view: 'yaml' | 'form'
  /** Soft-wraps long lines in the YAML editor. */
  yaml_wrap: boolean
  /** Diffs side by side, or in one column (phones always use one column). */
  diff_view: 'split' | 'unified'
  identities: { provider: string; email?: string }[]
}

export type Cv = {
  id: string
  title: string
  primary_locale: string
  locales: string[]
  archived_at: string | null
  created_at: string
  updated_at: string
  latest_version: number | null
}

export type Draft = {
  locale: string
  content: string
  revision: number
  /** The version the draft is tied to and compared with (null before the first version). */
  base_version: number | null
  /** Saving makes a new version; otherwise it defaults to overwriting base_version. */
  new_version: boolean
  dirty: boolean
  updated_at: string
}

export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly details: Record<string, unknown>

  constructor(status: number, code: string, message: string, details: Record<string, unknown> = {}) {
    super(message)
    this.status = status
    this.code = code
    this.details = details
  }
}

async function request<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`/api/v1${path}`, {
    method,
    credentials: 'same-origin',
    // A FormData body sets its own multipart content type.
    headers: body === undefined || body instanceof FormData ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined || body instanceof FormData ? body : JSON.stringify(body),
  })
  if (!res.ok) {
    const err = await res.json().catch(() => null)
    throw new ApiError(
      res.status,
      err?.error?.code ?? 'UNKNOWN',
      err?.error?.message ?? res.statusText,
      err?.error?.details ?? {},
    )
  }
  return res.status === 204 ? (undefined as T) : res.json()
}

// The instance's settings do not change while the page is open: one request serves every caller.
let instance: Promise<Instance> | undefined
export const getInstance = () =>
  (instance ??= request<Instance>('GET', '/instance').catch((err: unknown) => {
    instance = undefined
    throw err
  }))

/** Returns the signed-in user, or null when there is no session. */
export async function getMe(): Promise<Me | null> {
  try {
    return await request<Me>('GET', '/me')
  } catch (err) {
    if (err instanceof ApiError && err.status === 401) return null
    throw err
  }
}

export const logout = () => request<void>('POST', '/auth/logout')
/** ZIP of all the account's data (api.md "Auth"); a plain link downloads it. */
export const ACCOUNT_EXPORT_URL = '/api/v1/me/export'
/** Throws CONFIRMATION_INVALID unless `confirm` is the account's email. */
export const deleteAccount = (confirm: string) => request<void>('DELETE', '/me', { confirm })
export const updateMe = (patch: Partial<Pick<Me, 'ui_locale' | 'editor_view' | 'yaml_wrap' | 'diff_view'>>) =>
  request<Me>('PATCH', '/me', patch)

export const unlinkIdentity = (provider: string) => request<Me>('DELETE', `/me/identities/${encodeURIComponent(provider)}`)

/** Starts connecting another provider to the signed-in account; it comes back to /account. */
export const linkUrl = (provider: string) =>
  `/api/v1/auth/${encodeURIComponent(provider)}/login?link=1&return_to=%2Fapp%2Faccount`

export const loginUrl = (provider: string, returnTo: string) =>
  `/api/v1/auth/${encodeURIComponent(provider)}/login?return_to=${encodeURIComponent(returnTo)}`

export const listCvs = () => request<{ items: Cv[] }>('GET', '/cvs').then((r) => r.items)
export const getCv = (id: string) => request<Cv>('GET', `/cvs/${id}`)
export const createCv = (title: string, primaryLocale: string, theme?: string) =>
  request<Cv>('POST', '/cvs', { title, primary_locale: primaryLocale, theme })
export const updateCv = (id: string, patch: { title?: string; archived?: boolean }) =>
  request<Cv>('PATCH', `/cvs/${id}`, patch)
export const deleteCv = (id: string) => request<void>('DELETE', `/cvs/${id}`)

/** The CV's only draft, in its base language. */
export const getDraft = (id: string) => request<Draft>('GET', `/cvs/${id}/draft`)
/** Throws ApiError DRAFT_CONFLICT (details.revision) when ifRevision is stale. */
export const saveDraft = (id: string, content: string, ifRevision: number) =>
  request<Draft>('PUT', `/cvs/${id}/draft`, { content, if_revision: ifRevision })

export type RenderDiagnostic = {
  severity: 'error' | 'warning'
  path?: string
  message: string
  line?: number
  column?: number
  end_line?: number
  end_column?: number
}

export const validateYaml = (content: string) =>
  request<{ valid: boolean; diagnostics: RenderDiagnostic[] }>('POST', '/render/validate', { content })

/** Creates a CV from an uploaded rendercv YAML; invalid content is imported anyway. */
/** Queues an AI import of a PDF or image; the done task's result carries the YAML to
 * review. Throws AI_DISABLED, FILE_TOO_LARGE, FILE_UNSUPPORTED, IMPORT_IN_PROGRESS or
 * AI_QUOTA_EXCEEDED. */
export const importWithAI = (file: File, locale: string) => {
  const form = new FormData()
  form.append('locale', locale)
  form.append('file', file)
  return request<{ task_id: string }>('POST', '/cvs/import/ai', form)
}

/** Queues an AI tailoring of the version linked to a job application; the done task's
 * result carries the YAML to review. Throws AI_DISABLED, VERSION_REQUIRED,
 * DESCRIPTION_REQUIRED, TAILOR_IN_PROGRESS or AI_QUOTA_EXCEEDED. */
export const requestTailoring = (jobId: string, body?: { confirmed: string[]; requirements: string[] }) =>
  request<{ task_id: string }>('POST', `/job-descriptions/${jobId}/tailor`, body)

/** Queues an AI tailoring of a saved version to the user's own instruction, in `locale`
 * when the version has a finished translation in it. Throws INSTRUCTION_INVALID,
 * TAILOR_IN_PROGRESS, AI_QUOTA_EXCEEDED or VERSION_NOT_FOUND. */
export const requestInstructionTailoring = (cvId: string, version: number, body: { instruction: string; locale: string }) =>
  request<{ task_id: string }>('POST', `/cvs/${cvId}/versions/${version}/tailor`, body)

/** One of the job's requirements and whether the CV shows it. */
export type Requirement = { requirement: string; met: boolean }

/** The result of a done tailor task. */
export type Tailoring = {
  yaml: string
  valid: boolean
  /** The version tailored, its base language and the other languages it has. */
  version: number
  locale: string
  /** The version's other languages with content, besides the base. */
  locales: string[]
  /** The CV's base language; when `locale` is a translation, `base_yaml` is the base
   * content made from the tailored one, always saved with it. */
  base_locale: string
  base_yaml: string | null
  /** How much of the job the CV shows: score is the share of requirements met (0-100). */
  match: { score: number | null; requirements: Requirement[] }
  /** Skills the user confirmed having, added to the CV. */
  confirmed: string[]
  /** What it was tailored to: a job application, or the user's instruction. */
  job_description_id: string | null
  instruction: string | null
}

/** Saves a tailoring as the next version and machine-translates it. Throws DRAFT_DIRTY,
 * DRAFT_CONFLICT, TAILORING_UNAVAILABLE, VERSION_NOTHING_TO_SAVE or AI_QUOTA_EXCEEDED. */
export const applyTailoring = (
  cvId: string,
  taskId: string,
  /** `overwrite_draft` replaces the draft's unsaved changes, else they refuse the save. */
  body: {
    if_revision: number
    message: string
    translate: string[]
    overwrite_draft?: boolean
    /** The result in the editor's canonical layout, saved instead of the task's text. */
    yaml?: string
    base_yaml?: string
  },
) =>
  request<{
    number: number
    translations: { id: string; locale: string }[]
    /** The job application, now linked to the new version; null when it was deleted. */
    job_description: { id: string; version: number; locale: string } | null
  }>(
    'POST',
    `/cvs/${cvId}/tailorings/${taskId}/apply`,
    body,
  )

/** The result of a done AI import task. */
export type AIImport = { yaml: string; valid: boolean; locale: string; tokens: number }

export const importCv = (title: string, primaryLocale: string, content: string) =>
  request<{ cv: Cv; valid: boolean; diagnostics: RenderDiagnostic[] }>('POST', '/cvs/import', {
    title,
    primary_locale: primaryLocale,
    content,
  })

export const renderTypst = (content: string, seq: number) =>
  request<{ typst: string | null; diagnostics: RenderDiagnostic[]; seq: number }>('POST', '/render/typst', {
    content,
    seq,
  })

export type Version = {
  number: number
  message: string
  committed_locale: string
  engine_version: string
  created_at: string
  /** Last saved: created or overwritten. */
  updated_at: string
  /** The base content first, then the translations of this version. */
  locales: (Omit<Translation, 'content' | 'provider'> & {
    /** Base only: the saved draft holds exactly this content. */
    same_as_draft?: boolean | null
  })[]
  /** Job descriptions sent with this version (list only). */
  applications?: number
  /** Share links pinned to it (list only). */
  share_links?: number
}

export const getVersion = (id: string, n: number) => request<Version>('GET', `/cvs/${id}/versions/${n}`)
export const listVersions = (id: string) => request<{ items: Version[] }>('GET', `/cvs/${id}/versions`).then((r) => r.items)
/**
 * Saves the draft as a version, formatted by the server; `revision` is the draft's after it
 * took the formatted text. Throws CV_INVALID (details.diagnostics), DRAFT_CONFLICT, or
 * VERSION_NOTHING_TO_SAVE (with details.revision when the draft only took the formatting).
 */
export const createVersion = (id: string, message: string, ifRevision: number) =>
  request<{ number: number; revision: number }>('POST', `/cvs/${id}/versions`, { message, if_revision: ifRevision })
/**
 * Saves the draft over version `n`: its number, job applications and share links stay, its
 * translations are marked outdated. Throws as createVersion, plus VERSION_NOT_FOUND and
 * TRANSLATION_PENDING (a machine translation of it is in progress).
 */
export const overwriteVersion = (id: string, n: number, message: string, ifRevision: number) =>
  request<{ number: number; revision: number }>('PUT', `/cvs/${id}/versions/${n}`, { message, if_revision: ifRevision })
/** content in the canonical layout saved texts are stored in (the Format button). */
export const formatContent = (content: string) => request<{ content: string }>('POST', '/format', { content }).then((r) => r.content)
/** Throws VERSION_NOT_FOUND, or CONTENT_PENDING while a machine translation has no content. */
export const getTranslation = (id: string, n: number, locale: string) =>
  request<Translation>('GET', `/cvs/${id}/versions/${n}/content/${encodeURIComponent(locale)}`)
export const getVersionContent = (id: string, n: number, locale: string) =>
  getTranslation(id, n, locale).then((r) => r.content ?? '')

/** One language of a saved version: its base content or a translation (ADR-007). */
export type Translation = {
  locale: string
  origin: 'base' | 'machine' | 'manual'
  translation_status: 'none' | 'pending' | 'done' | 'failed'
  /** Made from the base content before the version was overwritten; translating again or
   * saving it by hand clears it. */
  outdated: boolean
  revision: number
  provider: string | null
  updated_at: string
  /** Absent while a machine translation is pending or failed. */
  content?: string
}

const translationsPath = (id: string, n: number) => `/cvs/${id}/versions/${n}/translations`

/** machine: queued (202, with its task); copy: a manual translation starting as the base.
 * Throws TRANSLATION_EXISTS (send replace), TRANSLATION_PENDING, TRANSLATION_DISABLED,
 * AI_QUOTA_EXCEEDED. */
export const createTranslation = (id: string, n: number, locale: string, method: 'machine' | 'copy', replace = false) =>
  request<{ translation: Translation; task?: { id: string; locale: string } }>('POST', translationsPath(id, n), {
    locale,
    method,
    replace,
  })
/** Throws CV_INVALID (details.diagnostics), TRANSLATION_CONFLICT (details.revision) or
 * TRANSLATION_PENDING. Saving clears `outdated`. */
export const saveTranslation = (id: string, n: number, locale: string, content: string, ifRevision: number) =>
  request<Translation>('PUT', `${translationsPath(id, n)}/${encodeURIComponent(locale)}`, { content, if_revision: ifRevision })
/** Throws TRANSLATION_IN_USE (details.applications, details.share_links). */
export const deleteTranslation = (id: string, n: number, locale: string) =>
  request<void>('DELETE', `${translationsPath(id, n)}/${encodeURIComponent(locale)}`)
/** Deletes a version; `force` unlinks its job applications and deletes its share links,
 * else either is VERSION_IN_USE (details.applications, details.share_links). */
export const deleteVersion = (id: string, n: number, force: boolean) =>
  request<void>('DELETE', `/cvs/${id}/versions/${n}${force ? '?force=true' : ''}`)
export const restoreVersion = (id: string, n: number, ifRevision: number) =>
  request<Draft>('POST', `/cvs/${id}/versions/${n}/restore`, { if_revision: ifRevision })
/** Puts the latest version's content in the draft, to be saved as a new version. Throws
 * NO_BASE_VERSION when the CV has no version, DRAFT_CONFLICT when stale. */
export const startNewVersion = (id: string, ifRevision: number) =>
  request<Draft>('POST', `/cvs/${id}/draft/new-version`, { if_revision: ifRevision })
export const discardDraft = (id: string, ifRevision: number) =>
  request<Draft>('DELETE', `/cvs/${id}/draft?if_revision=${ifRevision}`)

export const EXPORT_FORMATS = ['pdf', 'png', 'typst', 'markdown', 'html'] as const
export type ExportFormat = (typeof EXPORT_FORMATS)[number]

export type Artifact = {
  id: string
  format: ExportFormat
  media_type: string
  size_bytes: number
  filename: string
  download_url: string
}

export type Task = {
  id: string
  kind: 'export' | 'translate' | 'import' | 'tailor'
  status: 'queued' | 'running' | 'done' | 'failed'
  attempts: number
  error?: string
  result?: Record<string, unknown>
  download_url?: string
}

/** 200 with an artifact when an identical export is cached; otherwise a queued task.
 * Throws CV_INVALID (details.diagnostics), DRAFT_NOT_FOUND or VERSION_NOT_FOUND. */
export const requestExport = (cvId: string, version: number | 'draft', locale: string, format: ExportFormat) =>
  request<{ task_id: string; artifact?: Artifact }>('POST', '/exports', { cv_id: cvId, version, locale, format })
export const getTask = (id: string) => request<Task>('GET', `/tasks/${id}`)

export const JOB_STATUSES = ['saved', 'applied', 'interviewing', 'offer', 'rejected', 'withdrawn'] as const
export type JobStatus = (typeof JOB_STATUSES)[number]

export type JobDescription = {
  id: string
  cv_id: string
  cv_title: string
  version: number | null
  locale: string | null
  company: string
  title: string
  url: string | null
  description: string | null
  status: JobStatus
  status_changed_at: string
  notes: string | null
  created_at: string
  updated_at: string
}

export type JobInput = Partial<{
  cv_id: string
  version: number | null
  locale: string | null
  company: string
  title: string
  url: string
  description: string
  status: JobStatus
  notes: string
}>

export function listJobs(filter: { cv_id?: string; status?: string; q?: string } = {}) {
  const qs = new URLSearchParams(Object.entries(filter).filter(([, v]) => v) as [string, string][])
  return request<{ items: JobDescription[] }>('GET', `/job-descriptions${qs.size ? `?${qs}` : ''}`).then((r) => r.items)
}
export const createJob = (input: JobInput) => request<JobDescription>('POST', '/job-descriptions', input)
/** Throws VERSION_REQUIRED when moving past saved without a version. */
export const updateJob = (id: string, patch: JobInput) => request<JobDescription>('PATCH', `/job-descriptions/${id}`, patch)
export const deleteJob = (id: string) => request<void>('DELETE', `/job-descriptions/${id}`)

export type ShareLink = {
  id: string
  token: string
  url: string
  locale: string
  /** null: always the latest version */
  version: number | null
  enabled: boolean
  view_count: number
  created_at: string
}

export const listShareLinks = (cvId: string) =>
  request<{ items: ShareLink[] }>('GET', `/cvs/${cvId}/share-links`).then((r) => r.items)
export const createShareLink = (cvId: string, locale: string, version: number | null) =>
  request<ShareLink>('POST', `/cvs/${cvId}/share-links`, { locale, version })
export const updateShareLink = (id: string, patch: { enabled?: boolean; version?: number | null; locale?: string }) =>
  request<ShareLink>('PATCH', `/share-links/${id}`, patch)
export const deleteShareLink = (id: string) => request<void>('DELETE', `/share-links/${id}`)

export type PublicShare = { status: 'generating' } | { status: 'ready'; version: number; locale: string; pages: number }

/** Anonymous: throws ApiError NOT_FOUND for unknown or disabled links. */
export const getPublicShare = (token: string) => request<PublicShare>('GET', `/public/${encodeURIComponent(token)}`)
export const publicPageUrl = (token: string, n: number) => `/api/v1/public/${encodeURIComponent(token)}/pages/${n}`
export const publicPdfUrl = (token: string) => `/api/v1/public/${encodeURIComponent(token)}/download`
