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

export const renderTypst = (content: string, seq: number) =>
  request<{ typst: string | null; diagnostics: RenderDiagnostic[]; seq: number }>('POST', '/render/typst', {
    content,
    seq,
  })
