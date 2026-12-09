import { lazy, Suspense, useState } from 'react'
import { logout, type Me } from './api'
import CvList from './CvList'
import { navigate, usePath } from './router'

// The editor pulls in CodeMirror and typst.ts; load it only when a CV is opened.
const CvPage = lazy(() => import('./CvPage'))
const Applications = lazy(() => import('./Applications'))
const TranslationPage = lazy(() => import('./TranslationPage'))
const AccountPage = lazy(() => import('./AccountPage'))

const NAV = [
  ['/', 'CVs'],
  ['/applications', 'Applications'],
] as const

export default function Shell({ me }: { me: Me }) {
  const [busy, setBusy] = useState(false)
  const path = usePath()
  const cvMatch = path.match(/^\/cvs\/([0-9a-f-]{36})$/)
  const translationMatch = path.match(/^\/cvs\/([0-9a-f-]{36})\/versions\/(\d+)\/([a-z]{2})$/)

  async function onLogout() {
    setBusy(true)
    try {
      await logout()
    } finally {
      window.location.assign('/login')
    }
  }

  return (
    <>
      <header className="topbar">
        <strong>CVOps</strong>
        <nav className="nav">
          {NAV.map(([href, label]) => (
            <a
              key={href}
              href={href}
              aria-current={(href === '/' ? path === '/' || cvMatch !== null || translationMatch !== null : path === href) ? 'page' : undefined}
              onClick={(e) => {
                e.preventDefault()
                navigate(href)
              }}
            >
              {label}
            </a>
          ))}
        </nav>
        <div className="user">
          {me.avatar_url && <img src={me.avatar_url} alt="" width={28} height={28} />}
          <a
            href="/account"
            aria-current={path === '/account' ? 'page' : undefined}
            onClick={(e) => {
              e.preventDefault()
              navigate('/account')
            }}
          >
            {me.display_name || me.email}
          </a>
          <button type="button" onClick={onLogout} disabled={busy}>
            Sign out
          </button>
        </div>
      </header>
      <main className="app">
        {translationMatch ? (
          <Suspense fallback={null}>
            <TranslationPage
              key={path}
              cvId={translationMatch[1]}
              number={Number(translationMatch[2])}
              locale={translationMatch[3]}
            />
          </Suspense>
        ) : cvMatch ? (
          <Suspense fallback={null}>
            <CvPage key={cvMatch[1]} id={cvMatch[1]} />
          </Suspense>
        ) : path === '/account' ? (
          <Suspense fallback={null}>
            <AccountPage me={me} />
          </Suspense>
        ) : path === '/applications' ? (
          <Suspense fallback={null}>
            <Applications />
          </Suspense>
        ) : (
          <CvList />
        )}
      </main>
    </>
  )
}
