import { GithubLogo, GoogleLogo, SignIn } from '@phosphor-icons/react'
import { useEffect, useState, type ReactNode } from 'react'
import { getInstance, loginUrl, type Instance } from './api'
import { useT } from './i18n/i18n'
import SiteFooter from './site/SiteFooter'
import SiteHeader from './site/SiteHeader'

const providers: Record<string, { name: string; icon: ReactNode }> = {
  google: { name: 'Google', icon: <GoogleLogo size={16} /> },
  github: { name: 'GitHub', icon: <GithubLogo size={16} /> },
}

/** `/login?error=<code>` from the OAuth callback (api.md). */
const LOGIN_ERRORS = ['signup_not_allowed', 'email_unverified', 'email_in_use', 'login_failed'] as const
type LoginError = (typeof LOGIN_ERRORS)[number]

export default function LoginPage() {
  const t = useT()
  const [instance, setInstance] = useState<Instance | null>(null)
  const [loadError, setLoadError] = useState(false)
  const params = new URLSearchParams(window.location.search)
  const code = params.get('error')
  const error: LoginError | null = code === null ? null : LOGIN_ERRORS.includes(code as LoginError) ? (code as LoginError) : 'login_failed'
  const returnTo = params.get('return_to') ?? '/'

  useEffect(() => {
    getInstance().then(setInstance, () => setLoadError(true))
  }, [])

  return (
    <div className="site">
      <SiteHeader />
      <main className="login site-main" id="main">
        <h1>{t.login.heading}</h1>
        <p className="muted">{t.login.tagline}</p>

        {error && (
          <p role="alert" className="alert danger">
            {t.login[error]}
          </p>
        )}
        {loadError && (
          <p role="alert" className="alert danger">
            {t.common.serverUnreachable}
          </p>
        )}

        {instance && instance.providers.length === 0 && (
          <p className="alert danger">{t.login.noProviders}</p>
        )}
        <div className="providers">
          {instance?.providers.map((p) => (
            <a key={p} className="button" href={loginUrl(p, returnTo)}>
              {providers[p]?.icon ?? <SignIn size={16} />}
              {t.login.continueWith(providers[p]?.name ?? p)}
            </a>
          ))}
        </div>
      </main>
      <SiteFooter />
    </div>
  )
}
