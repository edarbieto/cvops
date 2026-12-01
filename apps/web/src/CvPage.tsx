import { useCallback, useEffect, useRef, useState } from 'react'
import { ApiError, getCv, getDraft, saveDraft, updateCv, type Cv } from './api'
import { navigate } from './router'

const AUTOSAVE_MS = 1000

type SaveState = 'saved' | 'pending' | 'saving' | 'conflict' | 'error'

const STATUS: Record<SaveState, string> = {
  saved: 'All changes saved',
  pending: 'Unsaved changes',
  saving: 'Saving…',
  conflict: 'Edited elsewhere',
  error: 'Save failed, retrying on next edit',
}

export default function CvPage({ id }: { id: string }) {
  const [cv, setCv] = useState<Cv | null>(null)
  const [content, setContent] = useState('')
  const [state, setState] = useState<SaveState>('saved')
  const [loadError, setLoadError] = useState<string | null>(null)
  const revision = useRef(0)
  const latest = useRef('')
  const timer = useRef<number | undefined>(undefined)

  useEffect(() => {
    getCv(id)
      .then(async (c) => {
        const d = await getDraft(c.id, c.primary_locale)
        revision.current = d.revision
        latest.current = d.content
        setCv(c)
        setContent(d.content)
      })
      .catch((e: Error) => setLoadError(e.message))
  }, [id])

  const save = useCallback(
    async (text: string, ifRevision: number) => {
      if (!cv) return
      setState('saving')
      try {
        const d = await saveDraft(cv.id, cv.primary_locale, text, ifRevision)
        revision.current = d.revision
        setState(latest.current === text ? 'saved' : 'pending')
      } catch (err) {
        if (err instanceof ApiError && err.code === 'DRAFT_CONFLICT') {
          revision.current = Number(err.details.revision)
          setState('conflict')
        } else {
          setState('error')
        }
      }
    },
    [cv],
  )

  // Debounced autosave; paused while a conflict is unresolved.
  useEffect(() => {
    if (state !== 'pending') return
    window.clearTimeout(timer.current)
    timer.current = window.setTimeout(() => save(latest.current, revision.current), AUTOSAVE_MS)
    return () => window.clearTimeout(timer.current)
  }, [content, state, save])

  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => {
      if (state !== 'saved') e.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [state])

  function onChange(text: string) {
    latest.current = text
    setContent(text)
    if (state !== 'conflict' && state !== 'saving') setState('pending')
  }

  async function reloadTheirs() {
    if (!cv) return
    const d = await getDraft(cv.id, cv.primary_locale)
    revision.current = d.revision
    latest.current = d.content
    setContent(d.content)
    setState('saved')
  }

  async function rename() {
    if (!cv) return
    const title = prompt('CV title', cv.title)?.trim()
    if (title && title !== cv.title) setCv(await updateCv(cv.id, { title }))
  }

  if (loadError) return <p className="alert">{loadError}</p>
  if (!cv) return null

  return (
    <>
      <nav className="crumbs">
        <a
          href="/"
          onClick={(e) => {
            e.preventDefault()
            navigate('/')
          }}
        >
          ← Your CVs
        </a>
      </nav>
      <div className="cv-head">
        <h1>{cv.title}</h1>
        <button type="button" onClick={rename}>
          Rename
        </button>
        <span className={`save-state ${state}`} role="status">
          {STATUS[state]}
        </span>
      </div>
      {state === 'conflict' && (
        <div className="alert">
          This draft was saved from another tab or device.{' '}
          <button type="button" onClick={reloadTheirs}>
            Load theirs (discard mine)
          </button>{' '}
          <button type="button" onClick={() => save(latest.current, revision.current)}>
            Keep mine (overwrite)
          </button>
        </div>
      )}
      <textarea
        className="yaml"
        spellCheck={false}
        value={content}
        onChange={(e) => onChange(e.target.value)}
        aria-label={`YAML (${cv.primary_locale})`}
      />
    </>
  )
}
