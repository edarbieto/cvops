import { CircleNotch, DownloadSimple, LinkBreak } from '@phosphor-icons/react'
import { useEffect, useState } from 'react'
import { ApiError, getPublicShare, publicPageUrl, publicPdfUrl, type PublicShare } from './api'
import { useT } from './i18n/i18n'
import SourceLink from './ui/SourceLink'

const POLL_MS = 3000

/** Read-only view of a shared CV: images of its pages and the PDF. No sign-in. */
export default function PublicViewer({ token }: { token: string }) {
  const t = useT()
  const [share, setShare] = useState<PublicShare | null>(null)
  const [error, setError] = useState<'notFound' | 'unavailable' | 'loadFailed' | null>(null)

  useEffect(() => {
    // Shared CVs stay out of search engines (the API also sends X-Robots-Tag).
    const meta = document.createElement('meta')
    meta.name = 'robots'
    meta.content = 'noindex, nofollow'
    document.head.append(meta)
    const referrer = document.createElement('meta')
    referrer.name = 'referrer'
    referrer.content = 'no-referrer'
    document.head.append(referrer)
    return () => {
      meta.remove()
      referrer.remove()
    }
  }, [])

  useEffect(() => {
    document.title = t.viewer.heading
  }, [t])

  useEffect(() => {
    let live = true
    let timer: ReturnType<typeof setTimeout> | undefined
    const load = () =>
      getPublicShare(token).then(
        (s) => {
          if (!live) return
          setShare(s)
          if (s.status === 'generating') timer = setTimeout(load, POLL_MS)
        },
        (err) => {
          if (!live) return
          if (err instanceof ApiError && err.status === 429) timer = setTimeout(load, POLL_MS * 3)
          else if (err instanceof ApiError && err.status === 404) setError('notFound')
          else if (err instanceof ApiError && err.status === 503) setError('unavailable')
          else setError('loadFailed')
        },
      )
    load()
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [token])

  return (
    <div className="public-view">
      <header className="topbar">
        <span className="brand">
          <span className="logo" aria-hidden="true">
            cv
          </span>
          CVOps
        </span>
        {share?.status === 'ready' && (
          <>
            <span className="muted small public-label">{t.viewer.sharedCv}</span>
            <span className="tag">v{share.version}</span>
            <span className="tag">{share.locale}</span>
          </>
        )}
        <span className="spacer" />
        <SourceLink />
        {share?.status === 'ready' && (
          <a className="button primary" href={publicPdfUrl(token)} download aria-label={t.viewer.download}>
            <DownloadSimple size={16} />
            <span className="public-download-verb">{t.viewer.downloadVerb}</span> {t.viewer.pdf}
          </a>
        )}
      </header>
      <main className="public-pages">
        <h1 className="sr-only">{t.viewer.heading}</h1>
        {error && (
          <div className="state">
            <LinkBreak size={20} className="muted" />
            <b>{t.viewer[error]}</b>
          </div>
        )}
        {!error && share?.status !== 'ready' && (
          <div className="state">
            <CircleNotch size={20} className="spin muted" />
            <b role="status">{t.viewer.preparing}</b>
          </div>
        )}
        {share?.status === 'ready' &&
          Array.from({ length: share.pages }, (_, i) => (
            <img key={i} src={publicPageUrl(token, i + 1)} alt={t.viewer.page(i + 1, share.pages)} />
          ))}
      </main>
    </div>
  )
}
