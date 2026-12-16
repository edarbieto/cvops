import { CaretDown, Info, Moon, SignOut, Sun, User } from '@phosphor-icons/react'
import { lazy, Suspense, useEffect, useRef, useState } from 'react'
import { logout, type Me } from './api'
import CvList from './CvList'
import { app, navigate, usePath } from './router'
import { useT } from './i18n/i18n'
import Menu from './ui/Menu'
import { useOnline } from './ui/online'
import { PrefsProvider } from './ui/PrefsProvider'
import SourceLink from './ui/SourceLink'
import { applyTheme, currentTheme, type Theme } from './ui/theme'

// The editor pulls in CodeMirror and typst.ts; load it only when a CV is opened.
const CvPage = lazy(() => import('./CvPage'))
const Applications = lazy(() => import('./Applications'))
const TranslationPage = lazy(() => import('./TranslationPage'))
const AccountPage = lazy(() => import('./AccountPage'))


export default function Shell({ me, onMeChange }: { me: Me; onMeChange: (me: Me) => void }) {
  const t = useT()
  const online = useOnline()
  const [busy, setBusy] = useState(false)
  const [theme, setTheme] = useState<Theme>(currentTheme)
  const path = usePath()
  const cvMatch = path.match(/^\/cvs\/([0-9a-f-]{36})$/)
  const translationMatch = path.match(/^\/cvs\/([0-9a-f-]{36})\/versions\/(\d+)\/([a-z]{2})$/)
  const main = useRef<HTMLElement>(null)
  const shownPath = useRef(path)

  useEffect(() => {
    // Pages with a name of their own (a CV, a translation) refine this title once loaded.
    const page =
      path === '/applications' ? t.shell.titleApplications
      : path === '/account' ? t.shell.titleAccount
      : path.includes('/versions/') ? t.shell.titleTranslation
      : path.startsWith('/cvs/') ? t.shell.titleCv
      : t.shell.titleCvs
    document.title = `${page} · CVOps`
    // After an in-app navigation, start screen readers and the Tab order at the new page.
    if (path !== shownPath.current) {
      shownPath.current = path
      main.current?.focus({ preventScroll: true })
    }
  }, [path, t])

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
    <PrefsProvider me={me} onMeChange={onMeChange}>
      <div className="shell">
        <a className="skip-link" href="#main">
          {t.shell.skipToContent}
        </a>
        <header className="topbar">
          <a
            className="brand"
            href={app('/')}
            onClick={(e) => {
              e.preventDefault()
              navigate('/')
            }}
          >
            <span className="logo" aria-hidden>
              cv
            </span>
            <span className="brand-name">CVOps</span>
          </a>
          <nav className="nav">
            {(
              [
                ['/', t.shell.navCvs],
                ['/applications', t.shell.navApplications],
              ] as const
            ).map(([href, label]) => (
              <a
                key={href}
                href={app(href)}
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
            <SourceLink />
            <button
              type="button"
              className="ghost icon"
              aria-label={theme === 'dark' ? t.shell.themeToLight : t.shell.themeToDark}
              title={theme === 'dark' ? t.shell.themeLight : t.shell.themeDark}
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
                { label: t.shell.account, icon: <User size={16} />, onSelect: () => navigate('/account') },
                { label: t.site.about, icon: <Info size={16} />, onSelect: () => window.location.assign('/about') },
                { separator: true },
                { label: t.shell.signOut, icon: <SignOut size={16} />, onSelect: onLogout, disabled: busy },
              ]}
            />
          </div>
        </header>
        {/* Mounted while online too, so screen readers hear the change. */}
        <div className={online ? 'sr-only' : 'offline-banner'} role="status">
          {!online && t.shell.offline}
        </div>
        {/* The one scroll container of the plain pages; the CV pages scroll inside their panes. */}
        <main className="main" id="main" tabIndex={-1} ref={main}>
          <div className="app">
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
                <AccountPage me={me} onMeChange={onMeChange} />
              </Suspense>
            ) : path === '/applications' ? (
              <Suspense fallback={null}>
                <Applications />
              </Suspense>
            ) : (
              <CvList />
            )}
          </div>
        </main>
      </div>
    </PrefsProvider>
  )
}
