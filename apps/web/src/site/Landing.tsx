import {
  Briefcase,
  Database,
  Export,
  GitDiff,
  HardDrives,
  LinkSimple,
  PencilSimpleLine,
  SignIn,
  Translate,
} from '@phosphor-icons/react'
import { useEffect } from 'react'
import type { Messages } from '../i18n/en'
import { useT } from '../i18n/i18n'
import { APP } from '../router'
import SiteFooter from './SiteFooter'
import SiteHeader from './SiteHeader'

const FEATURES: [keyof Messages['site']['features'], typeof Briefcase][] = [
  ['editor', PencilSimpleLine],
  ['history', GitDiff],
  ['translations', Translate],
  ['applications', Briefcase],
  ['exports', Export],
  ['share', LinkSimple],
  ['data', Database],
  ['selfHost', HardDrives],
]

// What a CV looks like in CVOps: a few lines of rendercv YAML (decorative).
const SAMPLE = `cv:
  name: Ada Lovelace
  location: London
  sections:
    experience:
      - company: Analytical Engines Ltd
        position: Programmer
        start_date: 1842-09
        end_date: present
        highlights:
          - Wrote the first published program
design:
  theme: classic`

/** The front page for visitors who are not signed in. */
export default function Landing({ signedIn }: { signedIn: boolean }) {
  const t = useT()
  useEffect(() => {
    document.title = t.site.landingTitle
  }, [t])
  return (
    <div className="site">
      <SiteHeader signedIn={signedIn} />
      <main className="site-main" id="main">
        <section className="hero">
          <div className="hero-text">
            <h1>{t.site.heroTitle}</h1>
            <p className="lead">{t.site.heroText}</p>
            <div className="hero-actions">
              {signedIn ? (
                <a className="button primary" href={APP}>
                  {t.site.yourCvs}
                </a>
              ) : (
                <a className="button primary" href="/login">
                  <SignIn size={16} />
                  {t.site.signIn}
                </a>
              )}
              <a className="button" href="/about">
                {t.site.about}
              </a>
            </div>
          </div>
          <pre className="hero-sample" aria-hidden="true">
            {SAMPLE}
          </pre>
        </section>
        <section aria-labelledby="features-heading">
          <h2 id="features-heading">{t.site.featuresHeading}</h2>
          <ul className="features">
            {FEATURES.map(([key, Icon]) => {
              const [title, text] = t.site.features[key]
              return (
                <li key={key}>
                  <span className="feature-icon" aria-hidden="true">
                    <Icon size={20} />
                  </span>
                  <h3>{title}</h3>
                  <p className="muted">{text}</p>
                </li>
              )
            })}
          </ul>
        </section>
      </main>
      <SiteFooter />
    </div>
  )
}
