import { ArrowCounterClockwise, FloppyDisk } from '@phosphor-icons/react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import {
  ApiError,
  applyTailoring,
  getDraft,
  getVersionContent,
  requestTailoring,
  type JobDescription,
  type Tailoring,
} from './api'
import DiffView from './editor/DiffView'
import type { Messages } from './i18n/en'
import { errorText, useT } from './i18n/i18n'
import { navigate } from './router'
import { taskErrorCode, waitForTask } from './tasks'
import { SLOW_SECONDS, useElapsed } from './ui/elapsed'
import { useToast } from './ui/toasts'

type State =
  | { step: 'working' }
  | { step: 'failed'; error: string }
  | { step: 'review'; taskId: string; result: Tailoring; before: string }

function failure(t: Messages, err: unknown) {
  return errorText(t, err)
}

/**
 * Tailors the version linked to a job application with AI (ADR-014): the result is shown
 * as a change against that version, and saving it makes a new version, translated into
 * the languages the user keeps checked (all of the version's other languages at first).
 */
export default function TailorPanel({ job, onClose }: { job: JobDescription; onClose: () => void }) {
  const t = useT()
  const toast = useToast()
  const [state, setState] = useState<State>({ step: 'working' })
  const [translate, setTranslate] = useState<string[]>([])
  const [message, setMessage] = useState(t.tailor.defaultMessage(job.title, job.company))
  const [error, setError] = useState<string | null>(null)
  const [saving, setSaving] = useState(false)
  const elapsed = useElapsed(state.step === 'working')

  // Each attempt tailors once; the state starts as 'working' and retry() resets it.
  const [attempt, setAttempt] = useState(0)
  // One request per attempt, even when StrictMode runs the effect twice.
  const inFlight = useRef<{ attempt: number; promise: Promise<State> } | null>(null)
  useEffect(() => {
    let live = true
    const tailor = async (): Promise<State> => {
      const { task_id } = await requestTailoring(job.id)
      const task = await waitForTask(task_id)
      if (task.status === 'failed') {
        const code = taskErrorCode(task.error)
        return { step: 'failed', error: code && t.errors[code] ? t.errors[code] : t.tailor.failed }
      }
      const result = task.result as Tailoring
      const before = await getVersionContent(job.cv_id, result.version, result.locale)
      return { step: 'review', taskId: task_id, result, before }
    }
    if (inFlight.current?.attempt !== attempt) inFlight.current = { attempt, promise: tailor() }
    inFlight.current.promise.then(
      (next) => {
        if (!live) return
        if (next.step === 'review') setTranslate(next.result.locales)
        setState(next)
      },
      (err: unknown) => live && setState({ step: 'failed', error: failure(t, err) }),
    )
    return () => {
      live = false
    }
  }, [attempt, job.id, job.cv_id, t])

  function retry() {
    setState({ step: 'working' })
    setError(null)
    setAttempt((n) => n + 1)
  }

  async function save(e: FormEvent) {
    e.preventDefault()
    if (state.step !== 'review') return
    setSaving(true)
    setError(null)
    try {
      const draft = await getDraft(job.cv_id)
      const res = await applyTailoring(job.cv_id, state.taskId, {
        if_revision: draft.revision,
        message: message.trim(),
        translate,
      })
      toast({
        kind: 'success',
        title: t.tailor.saved(res.number),
        description: res.translations.length > 0 ? t.tailor.translating(res.translations.length) : undefined,
      })
      onClose()
      navigate(`/cvs/${job.cv_id}`)
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'DRAFT_DIRTY' ? t.tailor.draftDirty : failure(t, err))
      setSaving(false)
    }
  }

  const toggle = (locale: string) =>
    setTranslate((cur) => (cur.includes(locale) ? cur.filter((l) => l !== locale) : [...cur, locale]))

  return (
    <form className="panel tailor-panel" onSubmit={save} aria-label={t.tailor.heading(job.company)} aria-busy={state.step === 'working'}>
      <div className="panel-head">
        <h2>{t.tailor.heading(job.company)}</h2>
        <span className="muted small">{job.title}</span>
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
          {state.before === state.result.yaml ? (
            <p className="alert">{t.tailor.unchanged}</p>
          ) : (
            <DiffView before={state.before} after={state.result.yaml} />
          )}
          {!state.result.valid && <p className="alert danger">{t.tailor.invalid}</p>}
          {state.result.locales.length > 0 && (
            <fieldset className="tailor-languages">
              <legend>{t.tailor.translateInto}</legend>
              {state.result.locales.map((locale) => (
                <label key={locale} className="check">
                  <input type="checkbox" checked={translate.includes(locale)} onChange={() => toggle(locale)} />
                  {t.fmt.language(locale)}
                </label>
              ))}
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
          <button type="button" onClick={retry} disabled={saving}>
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
