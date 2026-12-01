export type Instance = {
  providers: string[]
  signup_mode: 'open' | 'allowlist' | 'closed'
  version: string
}

export type Me = {
  id: string
  email: string
  display_name: string
  avatar_url: string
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
  base_version: number | null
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
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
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

export const getInstance = () => request<Instance>('GET', '/instance')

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

export const loginUrl = (provider: string, returnTo: string) =>
  `/api/v1/auth/${encodeURIComponent(provider)}/login?return_to=${encodeURIComponent(returnTo)}`

export const listCvs = () => request<{ items: Cv[] }>('GET', '/cvs').then((r) => r.items)
export const getCv = (id: string) => request<Cv>('GET', `/cvs/${id}`)
export const createCv = (title: string, primaryLocale: string) =>
  request<Cv>('POST', '/cvs', { title, primary_locale: primaryLocale })
export const updateCv = (id: string, patch: { title?: string; archived?: boolean }) =>
  request<Cv>('PATCH', `/cvs/${id}`, patch)
export const deleteCv = (id: string) => request<void>('DELETE', `/cvs/${id}`)

export const getDraft = (id: string, locale: string) =>
  request<Draft>('GET', `/cvs/${id}/drafts/${encodeURIComponent(locale)}`)
/** Throws ApiError DRAFT_CONFLICT (details.revision) when ifRevision is stale. */
export const saveDraft = (id: string, locale: string, content: string, ifRevision: number) =>
  request<Draft>('PUT', `/cvs/${id}/drafts/${encodeURIComponent(locale)}`, { content, if_revision: ifRevision })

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
  locales: { locale: string; translation_status: string; same_as_draft?: boolean }[]
  /** Job descriptions sent with this version (list only). */
  applications?: number
}

const draftPath = (id: string, locale: string) => `/cvs/${id}/drafts/${encodeURIComponent(locale)}`

export const listVersions = (id: string) => request<{ items: Version[] }>('GET', `/cvs/${id}/versions`).then((r) => r.items)
/** Throws CV_INVALID (details.diagnostics), VERSION_NOTHING_TO_SAVE or DRAFT_CONFLICT. */
export const createVersion = (id: string, locale: string, message: string, ifRevision: number) =>
  request<{ number: number }>('POST', `/cvs/${id}/versions`, { locale, message, if_revision: ifRevision })
export const getVersionContent = (id: string, n: number, locale: string) =>
  request<{ content: string }>('GET', `/cvs/${id}/versions/${n}/content/${encodeURIComponent(locale)}`).then((r) => r.content)
export const restoreVersion = (id: string, n: number, locale: string, ifRevision: number) =>
  request<Draft>('POST', `/cvs/${id}/versions/${n}/restore`, { locale, if_revision: ifRevision })
export const discardDraft = (id: string, locale: string, ifRevision: number) =>
  request<Draft>('DELETE', `${draftPath(id, locale)}?if_revision=${ifRevision}`)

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
  kind: 'export' | 'translate'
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
