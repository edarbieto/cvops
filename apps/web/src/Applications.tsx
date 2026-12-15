import { ArrowSquareOut, Briefcase, Check, DotsThree, MagnifyingGlass, PencilSimple, Plus, Trash } from '@phosphor-icons/react'
import { useEffect, useState, type FormEvent } from 'react'
import {
  ApiError,
  createJob,
  deleteJob,
  JOB_STATUSES,
  listCvs,
  listJobs,
  listVersions,
  updateJob,
  type Cv,
  type JobDescription,
  type JobInput,
  type JobStatus,
  type Version,
} from './api'
import ExportMenu from './ExportMenu'
import { languageName } from './locales'
import { navigate } from './router'
import { useDialog } from './ui/dialogs'
import Menu from './ui/Menu'
import { dateTime, timeAgo } from './ui/time'

const ERRORS: Record<string, string> = {
  VERSION_REQUIRED: 'Pick the CV version and language you sent before moving past "saved".',
  URL_INVALID: 'The link must start with http:// or https://.',
  COMPANY_INVALID: 'Company must have 1 to 200 characters.',
  TITLE_INVALID: 'Job title must have 1 to 200 characters.',
  CONTENT_TOO_LARGE: 'The description is limited to 50 KB and notes to 10 KB.',
  LOCALE_INVALID: 'That version has no content in the chosen language.',
}

function message(err: unknown) {
  if (err instanceof ApiError && ERRORS[err.code]) return ERRORS[err.code]
  return err instanceof Error ? err.message : String(err)
}

type Draft = {
  cv_id: string
  version: number | null
  locale: string
  company: string
  title: string
  url: string
  status: JobStatus
  description: string
  notes: string
}

function toDraft(j: JobDescription): Draft {
  return {
    cv_id: j.cv_id,
    version: j.version,
    locale: j.locale ?? '',
    company: j.company,
    title: j.title,
    url: j.url ?? '',
    status: j.status,
    description: j.description ?? '',
    notes: j.notes ?? '',
  }
}

type FormProps = {
  isNew: boolean
  cvs: Cv[]
  initial: Draft
  error: string | null
  onSubmit: (d: Draft) => void
  onCancel: () => void
}

function JobForm({ isNew, cvs, initial, error, onSubmit, onCancel }: FormProps) {
  const [d, setD] = useState(initial)
  const [versions, setVersions] = useState<Version[]>([])
  const set = <K extends keyof Draft>(k: K, v: Draft[K]) => setD((cur) => ({ ...cur, [k]: v }))

  useEffect(() => {
    let live = true
    if (d.cv_id) listVersions(d.cv_id).then((v) => live && setVersions(v), () => live && setVersions([]))
    return () => {
      live = false
    }
  }, [d.cv_id])

  const version = versions.find((v) => v.number === d.version)
  const locales = version?.locales.map((l) => l.locale) ?? []

  function pickCv(cvId: string) {
    setD((cur) => ({ ...cur, cv_id: cvId, version: null, locale: '' }))
    listVersions(cvId).then((v) => {
      setVersions(v)
      // Default to the latest version in the CV's primary language.
      const primary = cvs.find((c) => c.id === cvId)?.primary_locale ?? ''
      if (v[0]) setD((cur) => (cur.cv_id === cvId ? { ...cur, version: v[0].number, locale: primary } : cur))
    })
  }

  function pickVersion(value: string) {
    const n = value ? Number(value) : null
    const v = versions.find((x) => x.number === n)
    const keep = v?.locales.some((l) => l.locale === d.locale)
    setD((cur) => ({ ...cur, version: n, locale: n === null ? '' : keep ? cur.locale : (v?.locales[0]?.locale ?? '') }))
  }

  return (
    <form
      className="panel job-form"
      onSubmit={(e: FormEvent) => {
        e.preventDefault()
        onSubmit(d)
      }}
    >
      <div className="panel-head wide">
        <h2>{isNew ? 'New application' : 'Edit application'}</h2>
      </div>
      <label className="field">
        <span>Company</span>
        <input value={d.company} onChange={(e) => set('company', e.target.value)} maxLength={200} required />
      </label>
      <label className="field">
        <span>Job title</span>
        <input value={d.title} onChange={(e) => set('title', e.target.value)} maxLength={200} required />
      </label>
      <label className="field wide">
        <span>Link to the posting</span>
        <input type="url" value={d.url} onChange={(e) => set('url', e.target.value)} placeholder="https://…" />
      </label>
      <label className="field">
        <span>CV</span>
        <select value={d.cv_id} onChange={(e) => pickCv(e.target.value)} required>
          <option value="" disabled>
            Choose a CV
          </option>
          {cvs.map((c) => (
            <option key={c.id} value={c.id}>
              {c.title}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span>Version sent</span>
        <select value={d.version ?? ''} onChange={(e) => pickVersion(e.target.value)} disabled={!d.cv_id}>
          <option value="">Not sent yet</option>
          {versions.map((v) => (
            <option key={v.number} value={v.number}>
              V{v.number} — {v.message}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span>Language</span>
        <select value={d.locale} onChange={(e) => set('locale', e.target.value)} disabled={d.version === null}>
          {d.version === null && <option value="">—</option>}
          {locales.map((l) => (
            <option key={l} value={l}>
              {languageName(l)}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span>Status</span>
        <select value={d.status} onChange={(e) => set('status', e.target.value as JobStatus)}>
          {JOB_STATUSES.map((s) => (
            <option key={s} value={s}>
              {s}
            </option>
          ))}
        </select>
      </label>
      <label className="field wide">
        <span>Job description</span>
        <textarea value={d.description} onChange={(e) => set('description', e.target.value)} rows={6} />
      </label>
      <label className="field wide">
        <span>Notes</span>
        <textarea value={d.notes} onChange={(e) => set('notes', e.target.value)} rows={3} />
      </label>
      {error && <p className="alert danger wide">{error}</p>}
      <div className="wide panel-foot">
        <button type="button" onClick={onCancel}>
          Cancel
        </button>
        <button type="submit" className="primary">
          <Check size={16} />
          {isNew ? 'Add application' : 'Save changes'}
        </button>
      </div>
    </form>
  )
}

export default function Applications() {
  const dialog = useDialog()
  const params = new URLSearchParams(window.location.search)
  const [jobs, setJobs] = useState<JobDescription[] | null>(null)
  const [cvs, setCvs] = useState<Cv[]>([])
  const [filter, setFilter] = useState({ q: '', status: '', cv_id: params.get('cv_id') ?? '' })
  const [editing, setEditing] = useState<{ id: string | null; draft: Draft } | null>(null)
  const [formError, setFormError] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)

  const [tick, setTick] = useState(0)
  const reload = () => setTick((t) => t + 1)
  useEffect(() => {
    let live = true
    const t = setTimeout(
      () =>
        listJobs({ ...filter, q: filter.q.trim() }).then(
          (items) => live && setJobs(items),
          (e) => live && setError(message(e)),
        ),
      filter.q ? 250 : 0,
    )
    return () => {
      live = false
      clearTimeout(t)
    }
  }, [filter, tick])
  useEffect(() => {
    listCvs().then(setCvs, (e) => setError(message(e)))
  }, [])

  function startNew() {
    const cv = cvs.find((c) => c.id === filter.cv_id) ?? cvs.find((c) => !c.archived_at)
    setFormError(null)
    setEditing({
      id: null,
      draft: {
        cv_id: cv?.id ?? '',
        version: cv?.latest_version || null,
        locale: cv?.latest_version ? cv.primary_locale : '',
        company: '',
        title: '',
        url: '',
        status: 'saved',
        description: '',
        notes: '',
      },
    })
  }

  async function save(d: Draft) {
    const input: JobInput = {
      cv_id: d.cv_id,
      version: d.version,
      locale: d.version === null ? null : d.locale,
      company: d.company,
      title: d.title,
      url: d.url.trim(),
      status: d.status,
      description: d.description,
      notes: d.notes,
    }
    try {
      if (editing?.id) await updateJob(editing.id, input)
      else await createJob(input)
      setEditing(null)
      reload()
    } catch (err) {
      setFormError(message(err))
    }
  }

  async function changeStatus(j: JobDescription, status: JobStatus) {
    setError(null)
    try {
      await updateJob(j.id, { status })
      reload()
    } catch (err) {
      if (err instanceof ApiError && err.code === 'VERSION_REQUIRED') {
        // Ask for the version sent, with the new status preselected.
        setFormError(ERRORS.VERSION_REQUIRED)
        setEditing({ id: j.id, draft: { ...toDraft(j), status } })
      } else {
        setError(message(err))
      }
    }
  }

  async function remove(j: JobDescription) {
    const ok = await dialog.confirm({
      title: `Delete the application to ${j.company}?`,
      body: 'Its notes and the PDF sent with it are deleted. This cannot be undone.',
      confirmLabel: 'Delete application',
      danger: true,
    })
    if (!ok) return
    try {
      await deleteJob(j.id)
      reload()
    } catch (err) {
      setError(message(err))
    }
  }

  return (
    <div className="applications">
      <div className="page-head">
        <div>
          <h1>Applications</h1>
          {jobs && jobs.length > 0 && (
            <p className="muted small">
              {jobs.length} {jobs.length === 1 ? 'application' : 'applications'}
            </p>
          )}
        </div>
        <button type="button" className="primary" onClick={startNew} disabled={cvs.length === 0 || editing !== null}>
          <Plus size={16} />
          New application
        </button>
      </div>
      {editing && (
        <JobForm
          key={editing.id ?? 'new'}
          isNew={editing.id === null}
          cvs={cvs}
          initial={editing.draft}
          error={formError}
          onSubmit={save}
          onCancel={() => setEditing(null)}
        />
      )}
      <div className="apps-filters">
        <label className="search">
          <MagnifyingGlass size={16} />
          <input
          type="search"
          aria-label="Search company or title"
          placeholder="Search company or title"
          value={filter.q}
          onChange={(e) => setFilter((f) => ({ ...f, q: e.target.value }))}
          />
        </label>
        <select
          aria-label="Filter by status"
          value={filter.status}
          onChange={(e) => setFilter((f) => ({ ...f, status: e.target.value }))}
        >
          <option value="">All statuses</option>
          {JOB_STATUSES.map((s) => (
            <option key={s} value={s}>
              {s}
            </option>
          ))}
        </select>
        <select
          aria-label="Filter by CV"
          value={filter.cv_id}
          onChange={(e) => setFilter((f) => ({ ...f, cv_id: e.target.value }))}
        >
          <option value="">All CVs</option>
          {cvs.map((c) => (
            <option key={c.id} value={c.id}>
              {c.title}
            </option>
          ))}
        </select>
      </div>
      {error && <p className="alert danger">{error}</p>}
      {cvs.length === 0 && jobs !== null && (
        <div className="state">
          <Briefcase size={20} className="muted" />
          <b>No CVs yet</b>
          <p className="muted">Create a CV first, then track where you send it.</p>
        </div>
      )}
      {jobs?.length === 0 && cvs.length > 0 && (
        <div className="state">
          <Briefcase size={20} className="muted" />
          <b>{filter.q || filter.status || filter.cv_id ? 'No applications match' : 'No applications yet'}</b>
          <p className="muted">
            {filter.q || filter.status || filter.cv_id
              ? 'Try another search or filter.'
              : 'Keep track of each job you apply to and the exact CV version you sent.'}
          </p>
        </div>
      )}
      {jobs && jobs.length > 0 && (
        <table className="apps-table">
          <thead>
            <tr>
              <th>Company · role</th>
              <th>CV sent</th>
              <th>Status</th>
              <th>Since</th>
              <th>
                <span className="sr-only">Actions</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {jobs.map((j) => (
              <tr key={j.id}>
                <td>
                  <div className="row-title">
                    {j.company}
                    {j.url && (
                      <a className="ext" href={j.url} target="_blank" rel="noopener noreferrer" aria-label={`Open the ${j.company} posting`}>
                        <ArrowSquareOut size={14} />
                      </a>
                    )}
                  </div>
                  <div className="row-meta">{j.title}</div>
                </td>
                <td>
                  <a
                    href={`/cvs/${j.cv_id}`}
                    onClick={(e) => {
                      e.preventDefault()
                      navigate(`/cvs/${j.cv_id}`)
                    }}
                  >
                    {j.cv_title}
                  </a>
                  <div className="sent-with">
                    {j.version === null ? (
                      <span className="muted small">not sent yet</span>
                    ) : (
                      <>
                        <span className="tag">v{j.version}</span>
                        <span className="tag">{j.locale}</span>
                      </>
                    )}
                  </div>
                </td>
                <td>
                  <select
                    aria-label={`Status of ${j.company}`}
                    className={`job-status ${j.status}`}
                    value={j.status}
                    onChange={(e) => changeStatus(j, e.target.value as JobStatus)}
                  >
                    {JOB_STATUSES.map((s) => (
                      <option key={s} value={s}>
                        {s}
                      </option>
                    ))}
                  </select>
                </td>
                <td className="muted small" title={dateTime(j.status_changed_at)}>
                  {timeAgo(j.status_changed_at)}
                </td>
                <td>
<div className="row-actions">
                  {j.version !== null && j.locale && <ExportMenu cvId={j.cv_id} locale={j.locale} version={j.version} />}
                  <Menu
                    className="ghost icon"
                    label={`Actions for ${j.company}`}
                    trigger={<DotsThree size={16} weight="bold" />}
                    items={[
                      {
                        label: 'Edit…',
                        icon: <PencilSimple size={16} />,
                        disabled: editing !== null,
                        onSelect: () => {
                          setFormError(null)
                          setEditing({ id: j.id, draft: toDraft(j) })
                        },
                      },
                      { separator: true },
                      { label: 'Delete application…', icon: <Trash size={16} />, danger: true, onSelect: () => void remove(j) },
                    ]}
                  />
                </div>
</td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  )
}
