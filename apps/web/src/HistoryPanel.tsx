import {
  ArrowCounterClockwise,
  ArrowRight,
  Briefcase,
  CircleNotch,
  ClockCounterClockwise,
  GitDiff,
  Translate,
  WarningCircle,
} from '@phosphor-icons/react'
import { useEffect, useState } from 'react'
import { getVersionContent, listVersions, type Version } from './api'
import DiffView from './editor/DiffView'
import ExportMenu from './ExportMenu'
import { languageName, LANGUAGES } from './locales'
import { navigate } from './router'
import Menu from './ui/Menu'
import { dateTime, timeAgo } from './ui/time'

type Props = {
  cvId: string
  locale: string
  /** Current editor content, compared as "draft". */
  draft: () => string
  /** Bumped by the parent when versions change (save, restore). */
  refreshKey: number
  /** False while edits are not autosaved yet; same_as_draft compares the saved draft. */
  draftSaved: boolean
  onRestore: (n: number) => void
}

type Side = number | 'draft'

const go = (path: string) => (e: { preventDefault: () => void }) => {
  e.preventDefault()
  navigate(path)
}

/** A version's translations, each opening its editor, and a menu to start a new one. */
function Translations({ cvId, version, base }: { cvId: string; version: Version; base: string }) {
  const path = (locale: string) => `/cvs/${cvId}/versions/${version.number}/${locale}`
  const have = new Set(version.locales.map((l) => l.locale))
  const missing = Object.keys(LANGUAGES).filter((l) => !have.has(l))
  return (
    <span className="version-translations">
      {version.locales
        .filter((l) => l.locale !== base)
        .map((l) => (
          <a
            key={l.locale}
            href={path(l.locale)}
            className={`tag language-tag ${l.translation_status}`}
            title={`${languageName(l.locale)}: ${
              l.translation_status === 'pending'
                ? 'translating…'
                : l.translation_status === 'failed'
                  ? 'AI translation failed'
                  : l.origin === 'machine'
                    ? 'AI translation'
                    : 'translated by hand'
            }`}
            onClick={go(path(l.locale))}
          >
            {l.translation_status === 'pending' && <CircleNotch size={10} className="spin" />}
            {l.translation_status === 'failed' && <WarningCircle size={10} />}
            {l.locale}
          </a>
        ))}
      {missing.length > 0 && (
        <Menu
          className="ghost sm"
          label={`Translate V${version.number}`}
          trigger={
            <>
              <Translate size={14} />
              Translate
            </>
          }
          items={[
            { heading: `Translate V${version.number} to` },
            ...missing.map((l) => ({ label: languageName(l), hint: l.toUpperCase(), onSelect: () => navigate(path(l)) })),
          ]}
        />
      )}
    </span>
  )
}

export default function HistoryPanel({ cvId, locale, draft, refreshKey, draftSaved, onRestore }: Props) {
  const [versions, setVersions] = useState<Version[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [left, setLeft] = useState<Side | null>(null)
  const [right, setRight] = useState<Side>('draft')
  const [texts, setTexts] = useState<{ before: string; after: string } | null>(null)

  useEffect(() => {
    listVersions(cvId).then(
      (items) => {
        setVersions(items)
        setLeft((l) => l ?? items[0]?.number ?? null)
      },
      (e: Error) => setError(e.message),
    )
    // Reloaded after each autosave too, so same_as_draft follows the draft.
  }, [cvId, refreshKey, draftSaved])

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
      (e: Error) => setError(e.message),
    )
  }, [cvId, locale, left, right, draft, refreshKey])

  if (error) return <p className="alert danger">{error}</p>
  if (!versions) return null
  if (versions.length === 0)
    return (
      <div className="state history-empty">
        <ClockCounterClockwise size={20} className="muted" />
        <b>No versions yet</b>
        <p className="muted">Use “Save version” to keep a snapshot you can compare, translate, send and restore.</p>
      </div>
    )

  const label = (s: Side) => (s === 'draft' ? 'Draft' : `V${s}`)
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
                <span className="version-message">{v.message}</span>
                <span className="row-meta" title={dateTime(v.created_at)}>
                  {timeAgo(v.created_at)} · rendercv {v.engine_version}
                </span>
              </span>
            </button>
            <Translations cvId={cvId} version={v} base={locale} />
            {!!v.applications && (
              <a
                className="version-apps"
                href={`/applications?cv_id=${cvId}`}
                onClick={(e) => {
                    e.preventDefault()
                  navigate(`/applications?cv_id=${cvId}`)
                }}
              >
                <Briefcase size={14} />
                {v.applications}
              </a>
            )}
            {!sameAsDraft(v) && (
              <button type="button" className="ghost sm" onClick={() => onRestore(v.number)} title="Copy this version into the draft">
                <ArrowCounterClockwise size={14} />
                Restore
              </button>
            )}
          </li>
        ))}
      </ol>
      <div className="diff-bar">
        <GitDiff size={16} className="muted" />
        Compare
        <select aria-label="Older side" value={String(left)} onChange={(e) => setLeft(pick(e.target.value))}>
          {options.map((o) => (
            <option key={String(o)} value={String(o)}>
              {label(o)}
            </option>
          ))}
        </select>
        <ArrowRight size={14} className="muted" />
        <select aria-label="Newer side" value={String(right)} onChange={(e) => setRight(pick(e.target.value))}>
          {options.map((o) => (
            <option key={String(o)} value={String(o)}>
              {label(o)}
            </option>
          ))}
        </select>
        {texts && texts.before === texts.after && <span className="muted">no differences</span>}
        {typeof left === 'number' && (
          <span className="diff-bar-end">
            <ExportMenu cvId={cvId} locale={locale} version={left} label={`Export V${left}`} />
          </span>
        )}
      </div>
      {texts && <DiffView before={texts.before} after={texts.after} />}
    </div>
  )
}
