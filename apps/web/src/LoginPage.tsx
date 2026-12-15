import { GithubLogo, GoogleLogo, SignIn } from '@phosphor-icons/react'
import { useEffect, useState, type ReactNode } from 'react'
import { getInstance, loginUrl, type Instance } from './api'

const providers: Record<string, { label: string; icon: ReactNode }> = {
  google: { label: 'Continue with Google', icon: <GoogleLogo size={16} /> },
  github: { label: 'Continue with GitHub', icon: <GithubLogo size={16} /> },
}

const errorMessages: Record<string, string> = {
  signup_not_allowed: 'This instance does not accept new accounts for that email.',
  email_unverified: 'Your account at that provider has no verified email address.',
  email_in_use: 'An account with that email already exists. Sign in with the provider you used before.',
  login_failed: 'Sign-in failed. Please try again.',
}

export default function LoginPage() {
  const [instance, setInstance] = useState<Instance | null>(null)
  const [loadError, setLoadError] = useState(false)
  const params = new URLSearchParams(window.location.search)
  const error = params.get('error')
  const returnTo = params.get('return_to') ?? '/'

  useEffect(() => {
    getInstance().then(setInstance, () => setLoadError(true))
  }, [])

  return (
    <main className="login">
      <div className="brand login-brand">
        <span className="logo" aria-hidden="true">
          cv
        </span>
        CVOps
      </div>
      <h1>Sign in</h1>
      <p className="muted">Your CVs, versioned: edit, translate, share and track where you send them.</p>

      {error && (
        <p role="alert" className="alert danger">
          {errorMessages[error] ?? errorMessages.login_failed}
        </p>
      )}
      {loadError && (
        <p role="alert" className="alert danger">
          Cannot reach the server.
        </p>
      )}

      {instance && instance.providers.length === 0 && (
        <p className="alert danger">No sign-in provider is configured on this instance.</p>
      )}
      <div className="providers">
        {instance?.providers.map((p) => (
          <a key={p} className="button" href={loginUrl(p, returnTo)}>
            {providers[p]?.icon ?? <SignIn size={16} />}
            {providers[p]?.label ?? `Continue with ${p}`}
          </a>
        ))}
      </div>
    </main>
  )
}
