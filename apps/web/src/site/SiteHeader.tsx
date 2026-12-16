import { SignIn } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'
import { APP } from '../router'
import SourceLink from '../ui/SourceLink'

/** Top bar of the pages outside the app: landing, sign-in and About. */
export default function SiteHeader({ signedIn = false }: { signedIn?: boolean }) {
  const t = useT()
  const path = window.location.pathname
  return (
    <header className="topbar site-bar">
      <a className="brand" href="/">
        <span className="logo" aria-hidden="true">
          cv
        </span>
        <span className="brand-name">CVOps</span>
      </a>
      <span className="spacer" />
      <nav className="site-nav">
        <a href="/about" aria-current={path === '/about' ? 'page' : undefined}>
          {t.site.about}
        </a>
      </nav>
      <SourceLink />
      {signedIn ? (
        <a className="button primary" href={APP}>
          {t.site.yourCvs}
        </a>
      ) : (
        path !== '/login' && (
          <a className="button primary" href="/login">
            <SignIn size={16} />
            {t.site.signIn}
          </a>
        )
      )}
    </header>
  )
}
