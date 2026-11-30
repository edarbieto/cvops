import { useEffect, useState } from 'react'
import { getMe, type Me } from './api'
import LoginPage from './LoginPage'
import Shell from './Shell'

type State = { status: 'loading' } | { status: 'error' } | { status: 'ready'; me: Me | null }

export default function App() {
  const [state, setState] = useState<State>({ status: 'loading' })
  const onLoginPage = window.location.pathname === '/login'

  useEffect(() => {
    getMe().then(
      (me) => setState({ status: 'ready', me }),
      () => setState({ status: 'error' }),
    )
  }, [])

  useEffect(() => {
    if (state.status !== 'ready') return
    if (!state.me && !onLoginPage) {
      const returnTo = window.location.pathname + window.location.search
      window.location.replace(`/login?return_to=${encodeURIComponent(returnTo)}`)
    } else if (state.me && onLoginPage) {
      window.location.replace('/')
    }
  }, [state, onLoginPage])

  if (state.status === 'error') return <p className="app alert">Cannot reach the server.</p>
  if (state.status === 'loading') return null
  if (!state.me) return onLoginPage ? <LoginPage /> : null
  return onLoginPage ? null : <Shell me={state.me} />
}
