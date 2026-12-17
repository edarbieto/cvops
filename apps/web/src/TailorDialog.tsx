import { useEffect, useRef, useState, type FormEvent } from 'react'
import { createJob, listJobs, listVersions, type Cv, type JobDescription, type Version } from './api'
import TailorPanel, { type TailorSource } from './TailorPanel'
import { errorText, useT } from './i18n/i18n'
import { MIN_DESCRIPTION, tailorBlocker } from './tailoring'
import AutoTextarea from './ui/AutoTextarea'

const NEW = 'new'
const INSTRUCTION = 'instruction'
const MAX_INSTRUCTION = 1000

/**
 * Tailors a CV with AI from the CV view: to one of the CV's job applications, to a new one
 * made from a pasted offer (saved as an application, so the match and the tailored version
 * stay linked to it), or to the user's own instruction ("make it shorter"). Then the same
 * review as from the applications page. `onClose(saved)` tells whether a tailored version
 * was saved.
 */
export default function TailorDialog({ cv, onClose }: { cv: Cv; onClose: (saved: boolean) => void }) {
  const t = useT()
  const ref = useRef<HTMLDialogElement>(null)
  const [jobs, setJobs] = useState<JobDescription[] | null>(null)
  const [versions, setVersions] = useState<Version[]>([])
  const [choice, setChoice] = useState<string>(NEW)
  const [offer, setOffer] = useState({ company: '', title: '', url: '', description: '' })
  const [instruction, setInstruction] = useState('')
  // The version and language a new offer or an instruction tailors.
  const [target, setTarget] = useState({ version: 0, locale: '' })
  const [source, setSource] = useState<TailorSource | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  useEffect(() => {
    ref.current?.showModal()
  }, [])

  useEffect(() => {
    let live = true
    Promise.all([listJobs({ cv_id: cv.id }), listVersions(cv.id)]).then(
      ([j, v]) => {
        if (!live) return
        setJobs(j)
        setVersions(v)
        // The application most likely meant: the newest that can be tailored.
        const ready = j.find((x) => tailorBlocker(t, x) === null)
        if (ready) setChoice(ready.id)
        if (v[0]) setTarget({ version: v[0].number, locale: cv.primary_locale })
      },
      (err: unknown) => live && setError(errorText(t, err)),
    )
    return () => {
      live = false
    }
  }, [cv.id, cv.primary_locale, t])

  function finish(saved: boolean) {
    ref.current?.close()
    onClose(saved)
  }

  // Languages of the chosen version with content: the base and its finished translations.
  const version = versions.find((v) => v.number === target.version)
  const languages = (version?.locales ?? [])
    .filter((l) => l.translation_status === 'none' || l.translation_status === 'done')
    .map((l) => l.locale)

  const setField = (field: keyof typeof offer, value: string) => setOffer((o) => ({ ...o, [field]: value }))
  const picked = jobs?.find((j) => j.id === choice) ?? null

  async function start(e: FormEvent) {
    e.preventDefault()
    setError(null)
    if (picked) {
      const blocker = tailorBlocker(t, picked)
      if (blocker) return setError(blocker)
      return setSource({ kind: 'job', job: picked })
    }
    if (choice === INSTRUCTION) {
      const text = instruction.trim()
      if (text.length < 3) return setError(t.errors.INSTRUCTION_INVALID)
      return setSource({ kind: 'instruction', cvId: cv.id, ...target, instruction: text })
    }
    if (offer.description.trim().length < MIN_DESCRIPTION) return setError(t.errors.DESCRIPTION_REQUIRED)
    setBusy(true)
    try {
      const job = await createJob({
        cv_id: cv.id,
        version: target.version,
        locale: target.locale,
        company: offer.company.trim(),
        title: offer.title.trim(),
        ...(offer.url.trim() ? { url: offer.url.trim() } : {}),
        description: offer.description.trim(),
        status: 'saved',
      })
      setSource({ kind: 'job', job })
    } catch (err) {
      setError(errorText(t, err))
    } finally {
      setBusy(false)
    }
  }

  const versionAndLanguage = (
    <div className="panel-row">
      <label className="field">
        <span>{t.tailorFrom.version}</span>
        <select
          value={target.version}
          onChange={(e) => {
            const n = Number(e.target.value)
            const v = versions.find((x) => x.number === n)
            const keep = v?.locales.some((l) => l.locale === target.locale)
            setTarget((cur) => ({ version: n, locale: keep ? cur.locale : cv.primary_locale }))
          }}
        >
          {versions.map((v) => (
            <option key={v.number} value={v.number}>
              V{v.number} — {v.message}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span>{t.common.language}</span>
        <select value={target.locale} onChange={(e) => setTarget((cur) => ({ ...cur, locale: e.target.value }))}>
          {languages.map((l) => (
            <option key={l} value={l}>
              {t.fmt.language(l)}
            </option>
          ))}
        </select>
      </label>
    </div>
  )

  return (
    <dialog
      ref={ref}
      className="ink-dialog tailor-dialog"
      aria-labelledby="tailor-dialog-title"
      onCancel={(e) => {
        e.preventDefault()
        if (!busy) finish(false)
      }}
    >
      {source ? (
        <TailorPanel source={source} onClose={() => finish(false)} onSaved={() => finish(true)} />
      ) : (
        <form onSubmit={start}>
          <div className="ink-dialog-body">
            <h2 id="tailor-dialog-title">{t.tailorFrom.title}</h2>
            <p className="ink-dialog-text">{t.tailorFrom.body}</p>
            {jobs === null && !error && <p className="muted">…</p>}
            {jobs !== null && (
              <fieldset className="tailor-choices">
                <legend>{t.tailorFrom.which}</legend>
                {jobs.map((j) => {
                  const blocker = tailorBlocker(t, j)
                  return (
                    <label key={j.id} className="check" title={blocker ?? undefined}>
                      <input type="radio" name="tailor-to" checked={choice === j.id} onChange={() => setChoice(j.id)} />
                      <span>
                        <b>{j.company}</b> · {j.title}
                        <span className="muted small">
                          {' '}
                          {j.version !== null ? `V${j.version}${j.locale ? ` · ${j.locale.toUpperCase()}` : ''}` : t.applications.notSentShort}
                          {blocker && ` · ${t.tailorFrom.notReady}`}
                        </span>
                      </span>
                    </label>
                  )
                })}
                <label className="check">
                  <input type="radio" name="tailor-to" checked={choice === NEW} onChange={() => setChoice(NEW)} />
                  <b>{t.tailorFrom.newOffer}</b>
                </label>
                <label className="check">
                  <input type="radio" name="tailor-to" checked={choice === INSTRUCTION} onChange={() => setChoice(INSTRUCTION)} />
                  <span>
                    <b>{t.tailorFrom.instruction}</b> <span className="muted small">{t.tailorFrom.instructionHint}</span>
                  </span>
                </label>
              </fieldset>
            )}
            {jobs !== null && choice === NEW && (
              <div className="tailor-offer">
                <div className="panel-row">
                  <label className="field">
                    <span>{t.applications.company}</span>
                    <input value={offer.company} onChange={(e) => setField('company', e.target.value)} required maxLength={200} />
                  </label>
                  <label className="field">
                    <span>{t.applications.jobTitle}</span>
                    <input value={offer.title} onChange={(e) => setField('title', e.target.value)} required maxLength={200} />
                  </label>
                </div>
                <label className="field">
                  <span>{t.applications.link}</span>
                  <input type="url" value={offer.url} onChange={(e) => setField('url', e.target.value)} placeholder="https://" />
                </label>
                <label className="field">
                  <span>{t.applications.description}</span>
                  <AutoTextarea
                    value={offer.description}
                    onChange={(e) => setField('description', e.target.value)}
                    required
                    placeholder={t.tailorFrom.pasteOffer}
                  />
                </label>
                {versionAndLanguage}
                <p className="muted small">{t.tailorFrom.savedAsApplication}</p>
              </div>
            )}
            {jobs !== null && choice === INSTRUCTION && (
              <div className="tailor-offer">
                <label className="field">
                  <span>{t.tailorFrom.instructionLabel}</span>
                  <AutoTextarea
                    value={instruction}
                    onChange={(e) => setInstruction(e.target.value)}
                    required
                    maxLength={MAX_INSTRUCTION}
                    placeholder={t.tailorFrom.instructionPlaceholder}
                  />
                </label>
                {versionAndLanguage}
                <p className="muted small">{t.tailorFrom.instructionNote}</p>
              </div>
            )}
            {error && <p className="alert danger">{error}</p>}
          </div>
          <div className="ink-dialog-foot">
            <button type="button" onClick={() => finish(false)} disabled={busy}>
              {t.common.cancel}
            </button>
            <button type="submit" className="primary" disabled={busy || jobs === null}>
              {t.tailorFrom.start}
            </button>
          </div>
        </form>
      )}
    </dialog>
  )
}
