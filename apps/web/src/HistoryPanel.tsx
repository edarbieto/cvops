import {
  ArrowCounterClockwise,
  ArrowRight,
  Briefcase,
  CircleNotch,
  ClockCounterClockwise,
  Eye,
  GitDiff,
  LinkSimple,
  Translate,
  Trash,
  WarningCircle,
} from '@phosphor-icons/react'
import { useEffect, useState } from 'react'
import { getVersionContent, listVersions, type Version } from './api'
import DiffView from './editor/DiffView'
import DiffViewButton from './editor/DiffViewButton'
import WrapButton from './editor/WrapButton'
import ExportMenu from './ExportMenu'
import { errorText, useT } from './i18n/i18n'
import { CV_LANGUAGES } from './locales'
import { app, navigate } from './router'
import Menu from './ui/Menu'
import { useOnline } from './ui/online'

type Props = {
  cvId: string
  locale: string
  /** Current editor content, compared as "draft". */
  draft: () => string
  /** Bumped by the parent when versions change (save, restore). */
  refreshKey: number
  /** False while edits are not autosaved yet; same_as_draft compares the saved draft. */
  draftSaved: boolean
  /** The version the draft is tied to (saving updates it by default); null for a new version. */
  working: number | null
  onRestore: (n: number) => void
  onDelete: (v: Version) => void
  /** Opens the share links tab. */
  onShowShares: () => void
}

type Side = number | 'draft'

const go = (path: string) => (e: { preventDefault: () => void }) => {
  e.preventDefault()
  navigate(path)
}

/** A version's translations, each opening its editor, and a menu to start a new one. */
function Translations({ cvId, version, base }: { cvId: string; version: Version; base: string }) {
  const t = useT()
  const online = useOnline()
  const path = (locale: string) => `/cvs/${cvId}/versions/${version.number}/${locale}`
  const have = new Set(version.locales.map((l) => l.locale))
  const missing = CV_LANGUAGES.filter((l) => !have.has(l))
  return (
    <span className="version-translations">
      {version.locales
        .filter((l) => l.locale !== base)
        .map((l) => (
          <a
            key={l.locale}
            href={path(l.locale)}
            className={`tag language-tag ${l.translation_status}${l.outdated ? ' outdated' : ''}`}
            title={`${t.fmt.language(l.locale)}: ${
              l.translation_status === 'pending'
                ? t.history.translating
                : l.translation_status === 'failed'
                  ? t.history.aiFailed
                  : l.origin === 'machine'
                    ? t.history.aiTranslation
                    : t.history.byHand
            }${l.outdated ? ` · ${t.history.outdated}` : ''}`}
            onClick={go(path(l.locale))}
          >
            {l.translation_status === 'pending' && <CircleNotch size={10} className="spin" />}
            {l.translation_status === 'failed' && <WarningCircle size={10} />}
            {l.locale}
          </a>
        ))}
      {missing.length > 0 && (
        <Menu
          disabled={!online}
          className="ghost sm"
          label={t.history.translateVersion(version.number)}
          trigger={
            <>
              <Translate size={14} />
              <span className="tool-label">{t.history.translate}</span>
            </>
          }
          items={[
            { heading: t.history.translateTo(version.number) },
            ...missing.map((l) => ({ label: t.fmt.language(l), hint: l.toUpperCase(), onSelect: () => navigate(path(l)) })),
          ]}
        />
      )}
    </span>
  )
}

export default function HistoryPanel({ cvId, locale, draft, refreshKey, draftSaved, working, onRestore, onDelete, onShowShares }: Props) {
  const t = useT()
  const [versions, setVersions] = useState<Version[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [left, setLeft] = useState<Side | null>(null)
  const [right, setRight] = useState<Side>('draft')
  const [texts, setTexts] = useState<{ before: string; after: string } | null>(null)

  useEffect(() => {
    listVersions(cvId).then(
      (items) => {
        setVersions(items)
        // A deleted version leaves the comparison.
        const kept = (s: Side | null) => s === 'draft' || items.some((v) => v.number === s)
        setLeft((l) => (kept(l) ? l : (items[0]?.number ?? null)))
        setRight((r) => (kept(r) ? r : 'draft'))
      },
      (e) => setError(errorText(t, e)),
    )
    // Reloaded after each autosave too, so same_as_draft follows the draft.
  }, [cvId, refreshKey, draftSaved, t])

  // Machine translations take about a minute: follow them while any is pending.
  const pending = versions?.some((v) => v.locales.some((l) => l.translation_status === 'pending')) ?? false
  useEffect(() => {
    if (!pending) return
    const timer = window.setInterval(() => listVersions(cvId).then(setVersions, () => {}), 5000)
    return () => window.clearInterval(timer)
  }, [cvId, pending])

  useEffect(() => {
    if (left === null) return
    const load = (side: Side) => (side === 'draft' ? Promise.resolve(draft()) : getVersionContent(cvId, side, locale))
    Promise.all([load(left), load(right)]).then(
      ([before, after]) => setTexts({ before, after }),
      (e) => setError(errorText(t, e)),
    )
  }, [cvId, locale, left, right, draft, refreshKey, t])

  if (error) return <p className="alert danger">{error}</p>
  if (!versions) return null
  if (versions.length === 0)
    return (
      <div className="state history-empty">
        <ClockCounterClockwise size={20} className="muted" />
        <b>{t.history.emptyTitle}</b>
        <p className="muted">{t.history.emptyBody}</p>
      </div>
    )

  const label = (s: Side) => (s === 'draft' ? t.common.draft : t.common.version(s))
  // Restoring a version identical to the draft would change nothing.
  const sameAsDraft = (v: Version) =>
    draftSaved && v.locales.some((l) => l.locale === locale && l.same_as_draft === true)
  const options: Side[] = ['draft', ...versions.map((v) => v.number)]
  const pick = (value: string): Side => (value === 'draft' ? 'draft' : Number(value))

  return (
    <div className="history">
      <ol className="versions">
        {versions.map((v) => (
          <li key={v.number} className={left === v.number ? 'selected' : undefined}>
            <button type="button" className="version-pick" onClick={() => setLeft(v.number)} aria-pressed={left === v.number}>
              <span className="tag">v{v.number}</span>
              <span className="version-text">
                <span className="version-title">
                  <span className="version-message">{v.message}</span>
                  {working === v.number && (
                    <span className="tag solid" title={t.history.workingTitle}>
                      {t.history.working}
                    </span>
                  )}
                </span>
                <span className="row-meta" title={t.fmt.dateTime(v.created_at)}>
                  {t.history.meta(t.fmt.timeAgo(v.created_at), v.engine_version)}
                </span>
              </span>
            </button>
            <Translations cvId={cvId} version={v} base={locale} />
            {!!v.applications && (
              <a
                className="version-apps"
                title={t.history.applications(v.applications)}
                aria-label={t.history.applications(v.applications)}
                href={app(`/applications?cv_id=${cvId}`)}
                onClick={(e) => {
                  e.preventDefault()
                  navigate(`/applications?cv_id=${cvId}`)
                }}
              >
                <Briefcase size={14} />
                {v.applications}
              </a>
            )}
            {!!v.share_links && (
              <button
                type="button"
                className="version-apps"
                title={t.history.shareLinks(v.share_links)}
                aria-label={t.history.shareLinks(v.share_links)}
                onClick={onShowShares}
              >
                <LinkSimple size={14} />
                {v.share_links}
              </button>
            )}
            <a
              className="button ghost sm"
              href={app(`/cvs/${cvId}/versions/${v.number}/${locale}`)}
              title={t.history.viewTitle}
              aria-label={t.history.viewTitle}
              onClick={go(`/cvs/${cvId}/versions/${v.number}/${locale}`)}
            >
              <Eye size={14} />
            </a>
            {!sameAsDraft(v) && (
              <button type="button" className="ghost sm" onClick={() => onRestore(v.number)} title={t.history.restoreTitle}>
                <ArrowCounterClockwise size={14} />
                <span className="tool-label">{t.history.restore}</span>
              </button>
            )}
            <button type="button" className="ghost sm" onClick={() => onDelete(v)} title={t.history.deleteTitle} aria-label={t.history.deleteTitle}>
              <Trash size={14} />
            </button>
          </li>
        ))}
      </ol>
      <div className="diff-bar">
        <GitDiff size={16} className="muted" />
        <span className="tool-label">{t.history.compare}</span>
        <select aria-label={t.history.olderSide} value={String(left)} onChange={(e) => setLeft(pick(e.target.value))}>
          {options.map((o) => (
            <option key={String(o)} value={String(o)}>
              {label(o)}
            </option>
          ))}
        </select>
        <ArrowRight size={14} className="muted" />
        <select aria-label={t.history.newerSide} value={String(right)} onChange={(e) => setRight(pick(e.target.value))}>
          {options.map((o) => (
            <option key={String(o)} value={String(o)}>
              {label(o)}
            </option>
          ))}
        </select>
        {texts && texts.before === texts.after && <span className="muted">{t.history.noDifferences}</span>}
        <span className="diff-bar-end">
          {texts && texts.before !== texts.after && (
            <>
              <DiffViewButton />
              <WrapButton />
            </>
          )}
          {typeof left === 'number' && (
            <ExportMenu cvId={cvId} locale={locale} version={left} label={t.exportMenu.exportVersion(left)} />
          )}
        </span>
      </div>
      {texts && <DiffView before={texts.before} after={texts.after} />}
    </div>
  )
}
