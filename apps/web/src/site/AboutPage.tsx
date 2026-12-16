import { useEffect, useState } from 'react'
import { useT } from '../i18n/i18n'
import type { AssetManifest } from '../preview/protocol'
import { useInstance } from '../ui/instance'
import SourceLink from '../ui/SourceLink'
import SiteFooter from './SiteFooter'
import SiteHeader from './SiteHeader'

/** Written by the build (scripts/licenses.ts). */
type WebLicense = { name: string; version: string; license: string; url?: string; text: string }

type Loaded<T> = T | 'loading' | 'error'

function useJson<T>(url: string): Loaded<T> {
  const [data, setData] = useState<Loaded<T>>('loading')
  useEffect(() => {
    let live = true
    fetch(url)
      .then((res) => (res.ok ? (res.json() as Promise<T>) : Promise.reject(new Error(String(res.status)))))
      .then(
        (d) => live && setData(d),
        () => live && setData('error'),
      )
    return () => {
      live = false
    }
  }, [url])
  return data
}

/** A license whose text is fetched when it is first opened. */
function LazyNotice({ summary, files, base }: { summary: string; files: string[]; base: string }) {
  const t = useT()
  const [text, setText] = useState<string | null>(null)
  const [failed, setFailed] = useState(false)
  if (files.length === 0)
    return (
      <li className="license">
        <span className="license-plain">{summary}</span> <span className="muted small">{t.site.noNotice}</span>
      </li>
    )
  return (
    <li className="license">
      <details
        onToggle={(e) => {
          if (!e.currentTarget.open || text !== null) return
          Promise.all(files.map((f) => fetch(base + f).then((r) => (r.ok ? r.text() : Promise.reject(new Error(String(r.status)))))))
            .then((texts) => setText(texts.map((x) => x.trim()).join('\n\n')))
            .catch(() => setFailed(true))
        }}
      >
        <summary>{summary}</summary>
        {failed ? (
          <p role="alert" className="alert danger">
            {t.site.licensesUnavailable}
          </p>
        ) : (
          <pre tabIndex={0}>{text ?? t.site.loadingLicenses}</pre>
        )}
      </details>
    </li>
  )
}

/** About: versions, source code, license, warranty and third-party notices. */
export default function AboutPage({ signedIn }: { signedIn: boolean }) {
  const t = useT()
  const instance = useInstance()
  const manifest = useJson<AssetManifest>('/api/v1/assets/typst/manifest')
  const web = useJson<WebLicense[]>('/third-party-licenses.json')
  const source = instance?.source_url
  // The server's notices live in the repository; GitHub resolves HEAD to the default branch.
  const serverNotices = source && new URL(source).hostname === 'github.com' ? `${source}/blob/HEAD/THIRD_PARTY_LICENSES.md` : source

  useEffect(() => {
    document.title = t.site.aboutTitle
  }, [t])

  const status = (data: Loaded<unknown>) =>
    data === 'loading' ? (
      <p className="muted">{t.site.loadingLicenses}</p>
    ) : (
      <p role="alert" className="alert danger">
        {t.site.licensesUnavailable}
      </p>
    )

  return (
    <div className="site">
      <SiteHeader signedIn={signedIn} />
      <main className="site-main about" id="main">
        <h1>{t.site.aboutTitle}</h1>
        <p className="lead">{t.site.aboutIntro}</p>

        <section aria-labelledby="about-versions">
          <h2 id="about-versions">{t.site.versionsHeading}</h2>
          <dl className="about-versions">
            <dt>CVOps</dt>
            <dd>{instance?.version ?? '…'}</dd>
            <dt>{t.site.rendercv}</dt>
            <dd>{typeof manifest === 'object' ? manifest.engine_version : '…'}</dd>
          </dl>
        </section>

        <section aria-labelledby="about-source">
          <h2 id="about-source">{t.site.sourceHeading}</h2>
          <p>
            {t.site.sourceText}{' '}
            <a href="https://www.gnu.org/licenses/agpl-3.0.html" target="_blank" rel="noopener noreferrer">
              {t.site.licenseName}
            </a>
            .
          </p>
          {source && (
            <p className="about-source">
              {t.site.sourceInstance}{' '}
              <a href={source} target="_blank" rel="noopener noreferrer">
                {source.replace(/^https:\/\//, '')}
              </a>
              <SourceLink className="button ghost icon sm" />
            </p>
          )}
        </section>

        <section aria-labelledby="about-warranty">
          <h2 id="about-warranty">{t.site.warrantyHeading}</h2>
          <p>{t.site.warrantyText}</p>
          <p>{t.site.operatorText}</p>
        </section>

        <section aria-labelledby="about-credits">
          <h2 id="about-credits">{t.site.creditsHeading}</h2>
          <ul className="about-credits">
            <li>{t.site.credits.rendercv}</li>
            <li>{t.site.credits.typst}</li>
            <li>{t.site.credits.fonts}</li>
          </ul>
        </section>

        <section aria-labelledby="about-licenses">
          <h2 id="about-licenses">{t.site.licensesHeading}</h2>

          <h3>{t.site.browserHeading}</h3>
          <p className="muted">{t.site.browserText}</p>
          {Array.isArray(web) ? (
            <ul className="licenses">
              {web.map((p) => (
                <li key={`${p.name}@${p.version}`} className="license">
                  <details>
                    <summary>
                      {p.name} {p.version} <span className="muted">· {p.license}</span>
                    </summary>
                    {p.url && (
                      <p className="small">
                        <a href={p.url} target="_blank" rel="noopener noreferrer">
                          {t.site.projectPage}
                        </a>
                      </p>
                    )}
                    <pre tabIndex={0}>{p.text}</pre>
                  </details>
                </li>
              ))}
            </ul>
          ) : (
            status(web)
          )}

          <h3>{t.site.typstHeading}</h3>
          <p className="muted">{t.site.typstText}</p>
          {typeof manifest === 'object' ? (
            <ul className="licenses">
              {(manifest.licenses ?? []).map((l) => (
                <LazyNotice
                  key={`${l.kind}:${l.name}`}
                  base={manifest.base_url}
                  files={l.files}
                  summary={
                    l.kind === 'font' ? `${l.name} · ${t.site.font}` : `${l.name} ${l.version ?? ''} · ${t.site.typstPackage}`
                  }
                />
              ))}
            </ul>
          ) : (
            status(manifest)
          )}

          <h3>{t.site.serverHeading}</h3>
          <p>
            {t.site.serverText}{' '}
            {serverNotices ? (
              <a href={serverNotices} target="_blank" rel="noopener noreferrer">
                <code>THIRD_PARTY_LICENSES.md</code>
              </a>
            ) : (
              <code>THIRD_PARTY_LICENSES.md</code>
            )}
            .
          </p>
        </section>
      </main>
      <SiteFooter />
    </div>
  )
}
