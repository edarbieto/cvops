import { useEffect, useState } from 'react'
import { getInstance, loginUrl, type Instance } from './api'

const providerLabels: Record<string, string> = {
  google: 'Continue with Google',
  github: 'Continue with GitHub',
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
      <h1>CVOps</h1>
      <p className="muted">Your CVs, versioned.</p>

      {error && (
        <p role="alert" className="alert danger">
          {errorMessages[error] ?? errorMessages.login_failed}
        </p>
      )}
      {loadError && <p role="alert" className="alert danger">Cannot reach the server.</p>}

      {instance && instance.providers.length === 0 && (
        <p className="alert danger">No sign-in provider is configured on this instance.</p>
      )}
      <div className="providers">
        {instance?.providers.map((p) => (
          <a key={p} className="button" href={loginUrl(p, returnTo)}>
            {providerLabels[p] ?? `Continue with ${p}`}
          </a>
        ))}
      </div>
    </main>
  )
}
