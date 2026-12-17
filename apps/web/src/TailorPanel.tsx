import { ArrowCounterClockwise, FloppyDisk } from '@phosphor-icons/react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import {
  ApiError,
  applyTailoring,
  getDraft,
  getVersionContent,
  requestInstructionTailoring,
  requestTailoring,
  type JobDescription,
  type Tailoring,
} from './api'
import DiffView from './editor/DiffView'
import DiffViewButton from './editor/DiffViewButton'
import { formatYaml } from './form/yamlEdit'
import WrapButton from './editor/WrapButton'
import type { Messages } from './i18n/en'
import { errorText, useT } from './i18n/i18n'
import { navigate } from './router'
import { taskErrorCode, waitForTask } from './tasks'
import { SLOW_SECONDS, useElapsed } from './ui/elapsed'
import { useDialog } from './ui/dialogs'
import { useToast } from './ui/toasts'

type State =
  | { step: 'working' }
  | { step: 'failed'; error: string }
  | { step: 'review'; taskId: string; result: Tailoring; before: string }

function failure(t: Messages, err: unknown) {
  return errorText(t, err)
}

/** What to tailor to: a job application (its linked version), or the user's instruction
 * for a version in one of its languages. */
export type TailorSource =
  | { kind: 'job'; job: JobDescription }
  | { kind: 'instruction'; cvId: string; version: number; locale: string; instruction: string }

/**
 * Tailors a version with AI (ADR-014), to a job application or to an instruction: the
 * result is shown as a change against that version, and saving it makes a new version,
 * translated into the languages the user keeps checked (all of the version's other
 * languages at first).
 */
export default function TailorPanel({
  source,
  onClose,
  onSaved,
}: {
  source: TailorSource
  onClose: () => void
  /** Called after saving instead of opening the CV (the CV view is already open). */
  onSaved?: () => void
}) {
  const t = useT()
  const toast = useToast()
  const dialog = useDialog()
  const cvId = source.kind === 'job' ? source.job.cv_id : source.cvId
  const heading = source.kind === 'job' ? t.tailor.heading(source.job.company) : t.tailor.instructionHeading
  const [state, setState] = useState<State>({ step: 'working' })
  const [translate, setTranslate] = useState<string[]>([])
  const [message, setMessage] = useState(() =>
    source.kind === 'job'
      ? t.tailor.defaultMessage(source.job.title, source.job.company)
      : t.tailor.instructionMessage(source.instruction),
  )
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const elapsed = useElapsed(state.step === 'working')

  // Each attempt tailors once; the state starts as 'working' and retry() resets it. An
  // attempt after "add the ones I have" carries the confirmed skills and the earlier
  // requirements, so the match stays comparable.
  const [attempt, setAttempt] = useState<{ n: number; confirmed: string[]; requirements: string[] }>({
    n: 0,
    confirmed: [],
    requirements: [],
  })
  const [picked, setPicked] = useState<string[]>([])
  // One request per attempt, even when StrictMode runs the effect twice.
  const inFlight = useRef<{ n: number; promise: Promise<State> } | null>(null)
  useEffect(() => {
    let live = true
    const tailor = async (): Promise<State> => {
      const body = attempt.confirmed.length
        ? { confirmed: attempt.confirmed, requirements: attempt.requirements }
        : undefined
      const { task_id } =
        source.kind === 'job'
          ? await requestTailoring(source.job.id, body)
          : await requestInstructionTailoring(source.cvId, source.version, {
              instruction: source.instruction,
              locale: source.locale,
            })
      const task = await waitForTask(task_id)
      if (task.status === 'failed') {
        const code = taskErrorCode(task.error)
        return { step: 'failed', error: code && t.errors[code] ? t.errors[code] : t.tailor.failed }
      }
      // Both sides in the editor's canonical layout: the diff shows only what changed, and
      // what is saved is what the editor would save (no "draft" from layout alone).
      const raw = task.result as Tailoring
      const result = {
        ...raw,
        yaml: formatYaml(raw.yaml),
        base_yaml: raw.base_yaml === null ? null : formatYaml(raw.base_yaml),
      }
      const before = formatYaml(await getVersionContent(cvId, result.version, result.locale))
      return { step: 'review', taskId: task_id, result, before }
    }
    if (inFlight.current?.n !== attempt.n) inFlight.current = { n: attempt.n, promise: tailor() }
    inFlight.current.promise.then(
      (next) => {
        if (!live) return
        if (next.step === 'review') {
          setTranslate(next.result.locales)
          setPicked([])
        }
        setState(next)
      },
      (err: unknown) => live && setState({ step: 'failed', error: failure(t, err) }),
    )
    return () => {
      live = false
    }
    // The source never changes while the panel is open (it is keyed by it).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [attempt, cvId, t])

  function retry(confirmed = attempt.confirmed, requirements = attempt.requirements) {
    setState({ step: 'working' })
    setError(null)
    setAttempt((a) => ({ n: a.n + 1, confirmed, requirements }))
  }

  /** Adds the missing skills the user has, after a warning not to claim what they lack. */
  async function addPicked() {
    if (state.step !== 'review' || picked.length === 0) return
    const ok = await dialog.confirm({
      title: t.tailor.addWarningTitle,
      body: t.tailor.addWarningBody(picked),
      confirmLabel: t.tailor.addConfirm,
    })
    if (!ok) return
    retry(
      [...new Set([...attempt.confirmed, ...picked])],
      state.result.match.requirements.map((r) => r.requirement),
    )
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    if (state.step !== 'review') return
    setSaving(true)
    setError(null)
    try {
      const draft = await getDraft(cvId)
      // Unsaved changes in the draft are lost only when the user says so.
      if (draft.dirty) {
        const overwrite = await dialog.confirm({
          title: t.tailor.overwriteTitle,
          body: t.tailor.overwriteBody,
          confirmLabel: t.tailor.overwriteConfirm,
          danger: true,
        })
        if (!overwrite) {
          setError(t.tailor.draftDirty)
          setSaving(false)
          return
        }
      }
      const res = await applyTailoring(cvId, state.taskId, {
        if_revision: draft.revision,
        message: message.trim(),
        translate,
        overwrite_draft: draft.dirty,
        yaml: state.result.yaml,
        ...(state.result.base_yaml !== null ? { base_yaml: state.result.base_yaml } : {}),
      })
      toast({
        kind: 'success',
        title: t.tailor.saved(res.number),
        description:
          [
            res.job_description && t.tailor.linked(res.job_description.version),
            res.translations.length > 0 && t.tailor.translating(res.translations.length),
          ]
            .filter(Boolean)
            .join(' ') || undefined,
      })
      if (onSaved) onSaved()
      else {
        onClose()
        navigate(`/cvs/${cvId}`)
      }
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'DRAFT_DIRTY' ? t.tailor.draftDirty : failure(t, err))
      setSaving(false)
    }
  }

  const toggle = (locale: string) =>
    setTranslate((cur) => (cur.includes(locale) ? cur.filter((l) => l !== locale) : [...cur, locale]))

  return (
    <form className="panel tailor-panel" onSubmit={save} aria-label={heading} aria-busy={state.step === 'working'}>
      <div className="panel-head">
        <h2>{heading}</h2>
        <span className="muted small">{source.kind === 'job' ? source.job.title : `“${source.instruction}”`}</span>
      </div>
      {state.step === 'working' && (
        <p className="muted" role="status">
          {t.tailor.working(elapsed)}
          {elapsed >= SLOW_SECONDS && <span className="small slow-note">{t.ai.slow}</span>}
        </p>
      )}
      {state.step === 'failed' && <p className="alert danger">{state.error}</p>}
      {state.step === 'review' && (
        <>
          <p className="muted small">
            {t.tailor.review(state.result.version, t.fmt.language(state.result.locale))}
          </p>
          <Match
            result={state.result}
            picked={picked}
            onPick={(r) => setPicked((cur) => (cur.includes(r) ? cur.filter((x) => x !== r) : [...cur, r]))}
            onAdd={() => void addPicked()}
          />
          {state.before === state.result.yaml ? (
            <p className="alert">{t.tailor.unchanged}</p>
          ) : (
            <div className="tailor-diff">
              <div className="diff-tools">
                <DiffViewButton />
                <WrapButton />
              </div>
              <DiffView before={state.before} after={state.result.yaml} />
            </div>
          )}
          {!state.result.valid && <p className="alert danger">{t.tailor.invalid}</p>}
          {(state.result.locales.length > 0 || state.result.base_yaml) && (
            <fieldset className="tailor-languages">
              <legend>{t.tailor.translateInto}</legend>
              {state.result.base_yaml && (
                <label className="check" title={t.tailor.baseAlways}>
                  <input type="checkbox" checked disabled />
                  {t.tailor.baseLanguage(t.fmt.language(state.result.base_locale))}
                </label>
              )}
              {state.result.locales.map((locale) => (
                <label key={locale} className="check">
                  <input type="checkbox" checked={translate.includes(locale)} onChange={() => toggle(locale)} />
                  {t.fmt.language(locale)}
                </label>
              ))}
              {state.result.base_yaml && <p className="muted small">{t.tailor.baseAlways}</p>}
            </fieldset>
          )}
          <label className="field">
            <span>{t.tailor.message}</span>
            <input type="text" value={message} onChange={(e) => setMessage(e.target.value)} maxLength={500} required />
          </label>
        </>
      )}
      {error && <p className="alert danger">{error}</p>}
      <div className="panel-foot">
        <button type="button" onClick={onClose}>
          {t.tailor.discard}
        </button>
        {state.step !== 'working' && (
          <button type="button" onClick={() => retry()} disabled={saving}>
            <ArrowCounterClockwise size={16} />
            {t.tailor.retry}
          </button>
        )}
        {state.step === 'review' && (
          <button
            type="submit"
            className="primary"
            disabled={saving || !state.result.valid || state.before === state.result.yaml || !message.trim()}
          >
            <FloppyDisk size={16} />
            {t.tailor.save}
          </button>
        )}
      </div>
    </form>
  )
}

/** How much of the job the CV shows, what it lacks, and a way to add what the user has. */
function Match({
  result,
  picked,
  onPick,
  onAdd,
}: {
  result: Tailoring
  picked: string[]
  onPick: (requirement: string) => void
  onAdd: () => void
}) {
  const t = useT()
  const { score, requirements } = result.match
  if (score === null) return null
  const missing = requirements.filter((r) => !r.met)
  const met = requirements.filter((r) => r.met)
  return (
    <section className="match" aria-label={t.tailor.matchHeading}>
      <div className="match-score">
        <b>{t.tailor.matchScore(score)}</b>
        <span className="match-bar" aria-hidden="true">
          <span style={{ width: `${score}%` }} />
        </span>
        <span className="muted small">{t.tailor.matchOf(met.length, requirements.length)}</span>
      </div>
      {missing.length > 0 && (
        <fieldset className="match-missing">
          <legend>{t.tailor.missing}</legend>
          {missing.map((r) => (
            <label key={r.requirement} className="check">
              <input type="checkbox" checked={picked.includes(r.requirement)} onChange={() => onPick(r.requirement)} />
              {r.requirement}
            </label>
          ))}
          <div className="match-add">
            <button type="button" onClick={onAdd} disabled={picked.length === 0}>
              {t.tailor.addPicked(picked.length)}
            </button>
            <span className="muted small">{t.tailor.addHint}</span>
          </div>
        </fieldset>
      )}
      {met.length > 0 && (
        <details className="match-met">
          <summary>{t.tailor.met(met.length)}</summary>
          <p className="small">{met.map((r) => r.requirement).join(' · ')}</p>
        </details>
      )}
      {result.confirmed.length > 0 && <p className="muted small">{t.tailor.added(result.confirmed)}</p>}
    </section>
  )
}
