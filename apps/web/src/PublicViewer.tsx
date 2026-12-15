import { CircleNotch, DownloadSimple, LinkBreak } from '@phosphor-icons/react'
import { useEffect, useState } from 'react'
import { ApiError, getPublicShare, publicPageUrl, publicPdfUrl, type PublicShare } from './api'

const POLL_MS = 3000

/** Read-only view of a shared CV: images of its pages and the PDF. No sign-in. */
export default function PublicViewer({ token }: { token: string }) {
  const [share, setShare] = useState<PublicShare | null>(null)
  const [error, setError] = useState<string | null>(null)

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
    document.title = 'Shared CV'
    return () => {
      meta.remove()
      referrer.remove()
    }
  }, [])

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
          else if (err instanceof ApiError && err.status === 404) setError('This link does not exist or was turned off.')
          else if (err instanceof ApiError && err.status === 503) setError('This CV cannot be shown right now. Please try again later.')
          else setError('The CV could not be loaded.')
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
            <span className="muted small public-label">Shared CV</span>
            <span className="tag">v{share.version}</span>
            <span className="tag">{share.locale}</span>
            <span className="spacer" />
            <a className="button primary" href={publicPdfUrl(token)} download aria-label="Download PDF">
              <DownloadSimple size={16} />
              <span className="public-download-verb">Download</span> PDF
            </a>
          </>
        )}
      </header>
      <main className="public-pages">
        <h1 className="sr-only">Shared CV</h1>
        {error && (
          <div className="state">
            <LinkBreak size={20} className="muted" />
            <b>{error}</b>
          </div>
        )}
        {!error && share?.status !== 'ready' && (
          <div className="state">
            <CircleNotch size={20} className="spin muted" />
            <b role="status">Preparing the CV…</b>
          </div>
        )}
        {share?.status === 'ready' &&
          Array.from({ length: share.pages }, (_, i) => (
            <img key={i} src={publicPageUrl(token, i + 1)} alt={`Page ${i + 1} of ${share.pages}`} />
          ))}
      </main>
    </div>
  )
}
