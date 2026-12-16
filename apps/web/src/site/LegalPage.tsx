import { useEffect } from 'react'
import { useI18n } from '../i18n/i18n'
import { useInstance } from '../ui/instance'
import SiteFooter from './SiteFooter'
import SiteHeader from './SiteHeader'

/** When the texts last changed in substance: bump it with them. */
const UPDATED = '2026-12-16'

/** An operator contact: a mailto link for an email address, else the URL as given. */
function Contact({ value }: { value: string }) {
  const email = /^[^\s@]+@[^\s@]+$/.test(value)
  return (
    <a href={email ? `mailto:${value}` : value} target={email ? undefined : '_blank'} rel="noopener noreferrer">
      {value}
    </a>
  )
}

/** The privacy policy and the terms of use of this instance. */
export default function LegalPage({ kind, signedIn }: { kind: 'privacy' | 'terms'; signedIn: boolean }) {
  const { t, lang } = useI18n()
  const contact = useInstance()?.contact
  const title = kind === 'privacy' ? t.legal.privacyTitle : t.legal.termsTitle
  const intro = kind === 'privacy' ? t.legal.privacyIntro : t.legal.termsIntro
  const sections = kind === 'privacy' ? t.legal.privacy : t.legal.terms
  const updated = new Intl.DateTimeFormat(lang, { dateStyle: 'long' }).format(new Date(`${UPDATED}T12:00:00Z`))

  useEffect(() => {
    document.title = `${title} · CVOps`
  }, [title])

  return (
    <div className="site">
      <SiteHeader signedIn={signedIn} />
      <main className="site-main about legal" id="main">
        <h1>{title}</h1>
        <p className="muted small">{t.legal.updated(updated)}</p>
        <p className="lead">{intro}</p>
        <p>
          {contact ? (
            <>
              {t.legal.operatorContact} <Contact value={contact} />.
            </>
          ) : (
            t.legal.operator
          )}
        </p>
        {sections.map((s) => (
          <section key={s.heading}>
            <h2>{s.heading}</h2>
            {s.body.map((block, i) =>
              typeof block === 'string' ? (
                <p key={i}>{block}</p>
              ) : (
                <ul key={i}>
                  {block.map((item) => (
                    <li key={item}>{item}</li>
                  ))}
                </ul>
              ),
            )}
          </section>
        ))}
      </main>
      <SiteFooter />
    </div>
  )
}
