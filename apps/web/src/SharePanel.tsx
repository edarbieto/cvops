import { ArrowSquareOut, Copy, Eye, LinkSimple, Trash } from '@phosphor-icons/react'
import { useEffect, useState } from 'react'
import {
  ApiError,
  createShareLink,
  deleteShareLink,
  listShareLinks,
  listVersions,
  updateShareLink,
  type ShareLink,
  type Version,
} from './api'
import { languageName } from './locales'
import { useDialog } from './ui/dialogs'
import { dateTime, timeAgo } from './ui/time'
import { useToast } from './ui/toasts'

function message(err: unknown) {
  if (err instanceof ApiError && err.code === 'VERSION_NOT_FOUND') return 'Save a version in that language first.'
  if (err instanceof ApiError && err.code === 'LOCALE_INVALID') return 'That version has no content in this language.'
  return err instanceof Error ? err.message : String(err)
}

type Props = { cvId: string; locales: string[] }

export default function SharePanel({ cvId, locales }: Props) {
  const dialog = useDialog()
  const toast = useToast()
  const [links, setLinks] = useState<ShareLink[] | null>(null)
  const [versions, setVersions] = useState<Version[]>([])
  const [locale, setLocale] = useState(locales[0] ?? 'en')
  const [version, setVersion] = useState('latest')
  const [error, setError] = useState<string | null>(null)
  const [tick, setTick] = useState(0)

  useEffect(() => {
    let live = true
    Promise.all([listShareLinks(cvId), listVersions(cvId)]).then(
      ([l, v]) => {
        if (!live) return
        setLinks(l)
        setVersions(v)
      },
      (e) => live && setError(message(e)),
    )
    return () => {
      live = false
    }
  }, [cvId, tick])

  async function act(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      setTick((t) => t + 1)
    } catch (err) {
      setError(message(err))
    }
  }

  async function copy(link: ShareLink) {
    try {
      await navigator.clipboard.writeText(link.url)
      toast({ title: 'Link copied' })
    } catch {
      toast({ kind: 'error', title: 'Couldn’t copy', description: 'Select the link and copy it by hand.' })
    }
  }

  // Only the languages the chosen version has content in.
  const chosen = version === 'latest' ? versions[0] : versions.find((v) => String(v.number) === version)
  const available = (chosen?.locales ?? [])
    .filter((l) => l.translation_status === 'none' || l.translation_status === 'done')
    .map((l) => l.locale)
  const shareLocale = available.includes(locale) ? locale : (available[0] ?? locale)

  const versionOptions = (current: number | null) => (
    <>
      <option value="latest">Latest version{versions[0] ? ` (now V${versions[0].number})` : ''}</option>
      {versions.map((v) => (
        <option key={v.number} value={v.number}>
          V{v.number} — {v.message}
        </option>
      ))}
      {current !== null && !versions.some((v) => v.number === current) && <option value={current}>V{current}</option>}
    </>
  )
  const parse = (v: string) => (v === 'latest' ? null : Number(v))

  return (
    <div className="share-panel">
      <p className="muted">
        Anyone with a link can view and download that version of this CV, without signing in. Links are not
        indexed by search engines, and turning one off stops it at once.
      </p>
      <form
        className="share-new"
        onSubmit={(e) => {
          e.preventDefault()
          act(() => createShareLink(cvId, shareLocale, parse(version)))
        }}
      >
        <select aria-label="Version to share" value={version} onChange={(e) => setVersion(e.target.value)}>
          {versionOptions(null)}
        </select>
        {available.length > 1 && (
          <select aria-label="Language to share" value={shareLocale} onChange={(e) => setLocale(e.target.value)}>
            {available.map((l) => (
              <option key={l} value={l}>
                {languageName(l)}
              </option>
            ))}
          </select>
        )}
        <button type="submit" className="primary" disabled={versions.length === 0}>
          <LinkSimple size={16} />
          Create link
        </button>
      </form>
      {versions.length === 0 && links !== null && <p className="muted">Save a version to share it.</p>}
      {error && <p className="alert danger">{error}</p>}
      <ul className="share-links">
        {links?.map((l) => (
          <li key={l.id} className={l.enabled ? undefined : 'disabled'}>
            <div className="share-url">
              <input readOnly value={l.url} aria-label="Share link" onFocus={(e) => e.currentTarget.select()} />
              <button type="button" onClick={() => void copy(l)} disabled={!l.enabled}>
                <Copy size={16} />
                Copy
              </button>
              <a className="button icon" href={l.url} target="_blank" rel="noreferrer" title="Open" aria-label="Open the shared page" aria-disabled={!l.enabled}>
                <ArrowSquareOut size={16} />
              </a>
            </div>
            <div className="share-meta">
              <select
                aria-label="Shared version"
                value={l.version ?? 'latest'}
                onChange={(e) => act(() => updateShareLink(l.id, { version: parse(e.target.value) }))}
              >
                {versionOptions(l.version)}
              </select>
              <span className="tag">{l.locale}</span>
              <span className="muted small" title={dateTime(l.created_at)}>
                <Eye size={12} /> {l.view_count} view{l.view_count === 1 ? '' : 's'} · created {timeAgo(l.created_at)}
              </span>
              <label className="share-toggle">
                <input
                  type="checkbox"
                  checked={l.enabled}
                  onChange={(e) => act(() => updateShareLink(l.id, { enabled: e.target.checked }))}
                />
                {l.enabled ? 'On' : 'Off'}
              </label>
              <button
                type="button"
                className="ghost sm icon remove"
                aria-label="Delete link"
                title="Delete link"
                onClick={async () => {
                  const ok = await dialog.confirm({
                    title: 'Delete this link?',
                    body: 'It stops working for everyone who has it. This cannot be undone.',
                    confirmLabel: 'Delete link',
                    danger: true,
                  })
                  if (ok) act(() => deleteShareLink(l.id))
                }}
              >
                <Trash size={14} />
              </button>
            </div>
          </li>
        ))}
      </ul>
    </div>
  )
}
