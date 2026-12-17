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
import type { Messages } from './i18n/en'
import { errorText, useT } from './i18n/i18n'
import { useDialog } from './ui/dialogs'
import { useOnline } from './ui/online'
import { useToast } from './ui/toasts'

function message(t: Messages, err: unknown) {
  if (err instanceof ApiError && err.code === 'VERSION_NOT_FOUND') return t.share.versionNotFound
  return errorText(t, err)
}

type Props = { cvId: string; locales: string[] }

export default function SharePanel({ cvId, locales }: Props) {
  const t = useT()
  const online = useOnline()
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
      (e) => live && setError(message(t, e)),
    )
    return () => {
      live = false
    }
  }, [cvId, tick, t])

  async function act(fn: () => Promise<unknown>) {
    setError(null)
    try {
      await fn()
      setTick((t) => t + 1)
    } catch (err) {
      setError(message(t, err))
    }
  }

  async function copy(link: ShareLink) {
    try {
      await navigator.clipboard.writeText(link.url)
      toast({ title: t.share.copied })
    } catch {
      toast({ kind: 'error', title: t.share.copyFailed, description: t.share.copyByHand })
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
      <option value="latest">{versions[0] ? t.share.latestNow(versions[0].number) : t.share.latest}</option>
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
      <p className="muted">{t.share.intro}</p>
      <form
        className="share-new"
        onSubmit={(e) => {
          e.preventDefault()
          act(() => createShareLink(cvId, shareLocale, parse(version)))
        }}
      >
        <select aria-label={t.share.versionToShare} value={version} onChange={(e) => setVersion(e.target.value)}>
          {versionOptions(null)}
        </select>
        {available.length > 1 && (
          <select aria-label={t.share.languageToShare} value={shareLocale} onChange={(e) => setLocale(e.target.value)}>
            {available.map((l) => (
              <option key={l} value={l}>
                {t.fmt.language(l)}
              </option>
            ))}
          </select>
        )}
        <button type="submit" className="primary" disabled={versions.length === 0 || !online}>
          <LinkSimple size={16} />
          {t.share.create}
        </button>
      </form>
      {versions.length === 0 && links !== null && <p className="muted">{t.share.saveFirst}</p>}
      {error && <p className="alert danger">{error}</p>}
      <ul className="share-links">
        {links?.map((l) => (
          <li key={l.id} className={l.enabled ? undefined : 'disabled'}>
            <div className="share-url">
              <input readOnly value={l.url} aria-label={t.share.link} onFocus={(e) => e.currentTarget.select()} />
              <button type="button" onClick={() => void copy(l)} disabled={!l.enabled}>
                <Copy size={16} />
                {t.share.copy}
              </button>
              <a className="button icon" href={l.url} target="_blank" rel="noreferrer" title={t.share.open} aria-label={t.share.openPage} aria-disabled={!l.enabled}>
                <ArrowSquareOut size={16} />
              </a>
            </div>
            <div className="share-meta">
              <select
                aria-label={t.share.sharedVersion}
                value={l.version ?? 'latest'}
                onChange={(e) => act(() => updateShareLink(l.id, { version: parse(e.target.value) }))}
              >
                {versionOptions(l.version)}
              </select>
              <span className="tag">{l.locale}</span>
              <span className="muted small" title={t.fmt.dateTime(l.created_at)}>
                <Eye size={12} /> {t.share.stats(l.view_count, t.fmt.timeAgo(l.created_at))}
              </span>
              <span className="share-actions">
                <label className="share-toggle">
                  <input
                    type="checkbox"
                    checked={l.enabled}
                    onChange={(e) => act(() => updateShareLink(l.id, { enabled: e.target.checked }))}
                  />
                  {l.enabled ? t.share.on : t.share.off}
                </label>
                <button
                  type="button"
                  className="ghost sm icon remove"
                  aria-label={t.share.delete}
                  title={t.share.delete}
                  onClick={async () => {
                    const ok = await dialog.confirm({
                      title: t.share.deleteTitle,
                      body: t.share.deleteBody,
                      confirmLabel: t.share.delete,
                      danger: true,
                    })
                    if (ok) act(() => deleteShareLink(l.id))
                  }}
                >
                  <Trash size={14} />
                </button>
              </span>
            </div>
          </li>
        ))}
      </ul>
    </div>
  )
}
