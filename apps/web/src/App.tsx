import { lazy, Suspense, useEffect, useState } from 'react'
import { getMe, type Me } from './api'
import { useI18n, userLang } from './i18n/i18n'
import LoginPage from './LoginPage'
import PublicViewer from './PublicViewer'
import Shell from './Shell'

const Landing = lazy(() => import('./site/Landing'))
const AboutPage = lazy(() => import('./site/AboutPage'))
const LegalPage = lazy(() => import('./site/LegalPage'))

type State = { status: 'loading' } | { status: 'error' } | { status: 'ready'; me: Me | null }

const shared = window.location.pathname.match(/^\/s\/([A-Za-z0-9_-]{22})$/)

export default function App() {
  // Share links are public: no session lookup, no redirect to the login page.
  if (shared) return <PublicViewer token={shared[1]} />
  return <SignedInApp />
}

function SignedInApp() {
  const [state, setState] = useState<State>({ status: 'loading' })
  const path = window.location.pathname
  const onLoginPage = path === '/login'
  // Pages anyone can open: the landing (for visitors) and About.
  const legal = path === '/privacy' ? 'privacy' : path === '/terms' ? 'terms' : null
  const open = path === '/about' || path === '/' || legal !== null
  const { t, lang, setLang } = useI18n()

  useEffect(() => {
    getMe().then(
      async (me) => {
        // The account's language (or the browser's) before the first signed-in screen.
        if (me && lang !== 'xx') await setLang(userLang(me.ui_locale))
        setState({ status: 'ready', me })
      },
      () => setState({ status: 'error' }),
    )
    // Once, on load: later changes come from the account page.
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (state.status !== 'ready') return
    if (!state.me && !onLoginPage && !open) {
      const returnTo = window.location.pathname + window.location.search
      window.location.replace(`/login?return_to=${encodeURIComponent(returnTo)}`)
    } else if (state.me && onLoginPage) {
      window.location.replace('/')
    }
  }, [state, onLoginPage, open])

  if (state.status === 'error') return <p className="app alert">{t.common.serverUnreachable}</p>
  if (state.status === 'loading') return null
  if (legal)
    return (
      <Suspense fallback={null}>
        <LegalPage kind={legal} signedIn={state.me !== null} />
      </Suspense>
    )
  if (path === '/about')
    return (
      <Suspense fallback={null}>
        <AboutPage signedIn={state.me !== null} />
      </Suspense>
    )
  if (!state.me)
    return onLoginPage ? (
      <LoginPage />
    ) : path === '/' ? (
      <Suspense fallback={null}>
        <Landing />
      </Suspense>
    ) : null
  return onLoginPage ? null : <Shell me={state.me} onMeChange={(me) => setState({ status: 'ready', me })} />
}
