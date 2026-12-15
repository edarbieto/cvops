import { CaretDown, Moon, SignOut, Sun, User } from '@phosphor-icons/react'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { logout, type Me } from './api'
import CvList from './CvList'
import { navigate, usePath } from './router'
import Menu from './ui/Menu'
import { applyTheme, currentTheme, type Theme } from './ui/theme'

// The editor pulls in CodeMirror and typst.ts; load it only when a CV is opened.
const CvPage = lazy(() => import('./CvPage'))
const Applications = lazy(() => import('./Applications'))
const TranslationPage = lazy(() => import('./TranslationPage'))
const AccountPage = lazy(() => import('./AccountPage'))

const TITLES: Record<string, string> = { '/': 'CVs', '/applications': 'Applications', '/account': 'Account' }

const NAV = [
  ['/', 'CVs'],
  ['/applications', 'Applications'],
] as const

export default function Shell({ me }: { me: Me }) {
  const [busy, setBusy] = useState(false)
  const [theme, setTheme] = useState<Theme>(currentTheme)
  const path = usePath()
  const cvMatch = path.match(/^\/cvs\/([0-9a-f-]{36})$/)
  const translationMatch = path.match(/^\/cvs\/([0-9a-f-]{36})\/versions\/(\d+)\/([a-z]{2})$/)
  const main = useRef<HTMLElement>(null)
  const shownPath = useRef(path)

  useEffect(() => {
    // Pages with a name of their own (a CV, a translation) refine this title once loaded.
    const page = TITLES[path] ?? (path.includes('/versions/') ? 'Translation' : path.startsWith('/cvs/') ? 'CV' : 'CVs')
    document.title = `${page} · CVOps`
    // After an in-app navigation, start screen readers and the Tab order at the new page.
    if (path !== shownPath.current) {
      shownPath.current = path
      main.current?.focus({ preventScroll: true })
    }
  }, [path])

  async function onLogout() {
    setBusy(true)
    try {
      await logout()
    } finally {
      window.location.assign('/login')
    }
  }

  const name = me.display_name || me.email
  return (
    <>
      <a className="skip-link" href="#main">
        Skip to content
      </a>
      <header className="topbar">
        <a
          className="brand"
          href="/"
          onClick={(e) => {
            e.preventDefault()
            navigate('/')
          }}
        >
          <span className="logo" aria-hidden>
            cv
          </span>
          CVOps
        </a>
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
          <button
            type="button"
            className="ghost icon"
            aria-label={theme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'}
            title={theme === 'dark' ? 'Light theme' : 'Dark theme'}
            onClick={() => {
              const next = theme === 'dark' ? 'light' : 'dark'
              applyTheme(next)
              setTheme(next)
            }}
          >
            {theme === 'dark' ? <Sun size={16} /> : <Moon size={16} />}
          </button>
          <Menu
            className="ghost"
            trigger={
              <>
                {me.avatar_url ? <img src={me.avatar_url} alt="" width={20} height={20} /> : <User size={16} />}
                <span className="user-name">{name}</span>
                <CaretDown size={12} />
              </>
            }
            items={[
              { heading: me.email, plain: true },
              { label: 'Account', icon: <User size={16} />, onSelect: () => navigate('/account') },
              { separator: true },
              { label: 'Sign out', icon: <SignOut size={16} />, onSelect: onLogout, disabled: busy },
            ]}
          />
        </div>
      </header>
      <main className="app" id="main" tabIndex={-1} ref={main}>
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
