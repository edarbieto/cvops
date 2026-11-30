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

export class ApiError extends Error {
  readonly status: number
  readonly code: string

  constructor(status: number, code: string, message: string) {
    super(message)
    this.status = status
    this.code = code
  }
}

async function request<T>(method: string, path: string): Promise<T> {
  const res = await fetch(`/api/v1${path}`, { method, credentials: 'same-origin' })
  if (!res.ok) {
    const body = await res.json().catch(() => null)
    throw new ApiError(res.status, body?.error?.code ?? 'UNKNOWN', body?.error?.message ?? res.statusText)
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
