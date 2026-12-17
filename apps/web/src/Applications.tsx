import { ArrowSquareOut, Briefcase, Check, DotsThree, MagnifyingGlass, PencilSimple, Plus, Sparkle, Trash } from '@phosphor-icons/react'
import { useEffect, useState, type FormEvent } from 'react'
import {
  ApiError,
  createJob,
  deleteJob,
  getInstance,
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
import type { Messages } from './i18n/en'
import { errorText, useT } from './i18n/i18n'
import { app, navigate } from './router'
import { tailorBlocker } from './tailoring'
import TailorPanel from './TailorPanel'
import { useDialog } from './ui/dialogs'
import Menu from './ui/Menu'

/** The shortest job description the API tailors to (DESCRIPTION_REQUIRED). */

/** Errors worded for this page; the rest come from the shared catalogue. */
function message(t: Messages, err: unknown) {
  if (err instanceof ApiError && err.code === 'TITLE_INVALID') return t.applications.titleInvalid
  if (err instanceof ApiError && err.code === 'CONTENT_TOO_LARGE') return t.applications.contentTooLarge
  return errorText(t, err)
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
  const t = useT()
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
        <h2>{isNew ? t.applications.new : t.applications.edit}</h2>
      </div>
      <label className="field">
        <span>{t.applications.company}</span>
        <input value={d.company} onChange={(e) => set('company', e.target.value)} maxLength={200} required />
      </label>
      <label className="field">
        <span>{t.applications.jobTitle}</span>
        <input value={d.title} onChange={(e) => set('title', e.target.value)} maxLength={200} required />
      </label>
      <label className="field wide">
        <span>{t.applications.link}</span>
        <input type="url" value={d.url} onChange={(e) => set('url', e.target.value)} placeholder="https://…" />
      </label>
      <label className="field">
        <span>{t.applications.cv}</span>
        <select value={d.cv_id} onChange={(e) => pickCv(e.target.value)} required>
          <option value="" disabled>
            {t.applications.chooseCv}
          </option>
          {cvs.map((c) => (
            <option key={c.id} value={c.id}>
              {c.title}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span>{t.applications.versionSent}</span>
        <select value={d.version ?? ''} onChange={(e) => pickVersion(e.target.value)} disabled={!d.cv_id}>
          <option value="">{t.applications.notSent}</option>
          {versions.map((v) => (
            <option key={v.number} value={v.number}>
              V{v.number} — {v.message}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span>{t.common.language}</span>
        <select value={d.locale} onChange={(e) => set('locale', e.target.value)} disabled={d.version === null}>
          {d.version === null && <option value="">—</option>}
          {locales.map((l) => (
            <option key={l} value={l}>
              {t.fmt.language(l)}
            </option>
          ))}
        </select>
      </label>
      <label className="field">
        <span>{t.applications.status}</span>
        <select value={d.status} onChange={(e) => set('status', e.target.value as JobStatus)}>
          {JOB_STATUSES.map((s) => (
            <option key={s} value={s}>
              {t.applications.statuses[s]}
            </option>
          ))}
        </select>
      </label>
      <label className="field wide">
        <span>{t.applications.description}</span>
        <textarea value={d.description} onChange={(e) => set('description', e.target.value)} rows={6} />
      </label>
      <label className="field wide">
        <span>{t.applications.notes}</span>
        <textarea value={d.notes} onChange={(e) => set('notes', e.target.value)} rows={3} />
      </label>
      {error && <p className="alert danger wide">{error}</p>}
      <div className="wide panel-foot">
        <button type="button" onClick={onCancel}>
          {t.common.cancel}
        </button>
        <button type="submit" className="primary">
          <Check size={16} />
          {isNew ? t.applications.add : t.applications.saveChanges}
        </button>
      </div>
    </form>
  )
}

export default function Applications() {
  const t = useT()
  const dialog = useDialog()
  const params = new URLSearchParams(window.location.search)
  const [jobs, setJobs] = useState<JobDescription[] | null>(null)
  const [cvs, setCvs] = useState<Cv[]>([])
  const [filter, setFilter] = useState({ q: '', status: '', cv_id: params.get('cv_id') ?? '' })
  const [editing, setEditing] = useState<{ id: string | null; draft: Draft } | null>(null)
  const [formError, setFormError] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [aiEnabled, setAiEnabled] = useState(false)
  const [tailoring, setTailoring] = useState<JobDescription | null>(null)

  const [tick, setTick] = useState(0)
  const reload = () => setTick((t) => t + 1)
  useEffect(() => {
    let live = true
    const timer = setTimeout(
      () =>
        listJobs({ ...filter, q: filter.q.trim() }).then(
          (items) => live && setJobs(items),
          (e) => live && setError(message(t, e)),
        ),
      filter.q ? 250 : 0,
    )
    return () => {
      live = false
      clearTimeout(timer)
    }
  }, [filter, tick, t])
  useEffect(() => {
    listCvs().then(setCvs, (e) => setError(message(t, e)))
  }, [t])
  useEffect(() => {
    getInstance().then((i) => setAiEnabled(i.ai?.enabled ?? false), () => {})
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
      setFormError(message(t, err))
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
        setFormError(t.errors.VERSION_REQUIRED)
        setEditing({ id: j.id, draft: { ...toDraft(j), status } })
      } else {
        setError(message(t, err))
      }
    }
  }

  /** Tailoring needs the version sent and the offer's text: when one is missing, the
   * application opens for editing and says what to add. */
  function startTailoring(j: JobDescription) {
    setError(null)
    const missing = tailorBlocker(t, j)
    if (missing) {
      setFormError(missing)
      setEditing({ id: j.id, draft: toDraft(j) })
      return
    }
    setTailoring(j)
  }

  async function remove(j: JobDescription) {
    const ok = await dialog.confirm({
      title: t.applications.deleteTitle(j.company),
      body: t.applications.deleteBody,
      confirmLabel: t.applications.deleteConfirm,
      danger: true,
    })
    if (!ok) return
    try {
      await deleteJob(j.id)
      reload()
    } catch (err) {
      setError(message(t, err))
    }
  }

  return (
    <div className="applications">
      <div className="page-head">
        <div>
          <h1>{t.applications.heading}</h1>
          {jobs && jobs.length > 0 && <p className="muted small">{t.applications.count(jobs.length)}</p>}
        </div>
        <button type="button" className="primary" onClick={startNew} disabled={cvs.length === 0 || editing !== null}>
          <Plus size={16} />
          {t.applications.new}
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
      {tailoring && <TailorPanel key={tailoring.id} source={{ kind: 'job', job: tailoring }} onClose={() => setTailoring(null)} />}
      <div className="apps-filters">
        <label className="search">
          <MagnifyingGlass size={16} />
          <input
          type="search"
          aria-label={t.applications.search}
          placeholder={t.applications.search}
          value={filter.q}
          onChange={(e) => setFilter((f) => ({ ...f, q: e.target.value }))}
          />
        </label>
        <select
          aria-label={t.applications.filterStatus}
          value={filter.status}
          onChange={(e) => setFilter((f) => ({ ...f, status: e.target.value }))}
        >
          <option value="">{t.applications.allStatuses}</option>
          {JOB_STATUSES.map((s) => (
            <option key={s} value={s}>
              {t.applications.statuses[s]}
            </option>
          ))}
        </select>
        <select
          aria-label={t.applications.filterCv}
          value={filter.cv_id}
          onChange={(e) => setFilter((f) => ({ ...f, cv_id: e.target.value }))}
        >
          <option value="">{t.applications.allCvs}</option>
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
          <b>{t.common.noCvsYet}</b>
          <p className="muted">{t.applications.noCvsBody}</p>
        </div>
      )}
      {jobs?.length === 0 && cvs.length > 0 && (
        <div className="state">
          <Briefcase size={20} className="muted" />
          <b>{filter.q || filter.status || filter.cv_id ? t.applications.noMatch : t.applications.noneYet}</b>
          <p className="muted">
            {filter.q || filter.status || filter.cv_id ? t.applications.noMatchBody : t.applications.noneBody}
          </p>
        </div>
      )}
      {jobs && jobs.length > 0 && (
        <table className="apps-table">
          <thead>
            <tr>
              <th>{t.applications.colCompany}</th>
              <th>{t.applications.colCv}</th>
              <th>{t.applications.colStatus}</th>
              <th>{t.applications.colSince}</th>
              <th>
                <span className="sr-only">{t.applications.colActions}</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {jobs.map((j) => (
              <tr key={j.id}>
                <td>
                  <div className="row-title">
                    <span className="company">{j.company}</span>
                    {j.url && (
                      <a className="ext" href={j.url} target="_blank" rel="noopener noreferrer" aria-label={t.applications.openPosting(j.company)}>
                        <ArrowSquareOut size={14} />
                      </a>
                    )}
                  </div>
                  <div className="row-meta">{j.title}</div>
                </td>
                <td>
                  <a
                    href={app(`/cvs/${j.cv_id}`)}
                    onClick={(e) => {
                      e.preventDefault()
                      navigate(`/cvs/${j.cv_id}`)
                    }}
                  >
                    {j.cv_title}
                  </a>
                  <div className="sent-with">
                    {j.version === null ? (
                      <span className="muted small">
                        {/* Past "saved" without a version: the version it was sent with was deleted. */}
                        {j.status === 'saved' ? t.applications.notSentShort : t.applications.versionDeleted}
                      </span>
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
                    aria-label={t.applications.statusOf(j.company)}
                    className={`job-status ${j.status}`}
                    value={j.status}
                    onChange={(e) => changeStatus(j, e.target.value as JobStatus)}
                  >
                    {JOB_STATUSES.map((s) => (
                      <option key={s} value={s}>
                        {t.applications.statuses[s]}
                      </option>
                    ))}
                  </select>
                </td>
                <td className="muted small" title={t.fmt.dateTime(j.status_changed_at)}>
                  {t.fmt.timeAgo(j.status_changed_at)}
                </td>
                <td>
<div className="row-actions">
                  {j.version !== null && j.locale && <ExportMenu cvId={j.cv_id} locale={j.locale} version={j.version} />}
                  <Menu
                    className="ghost icon"
                    label={t.common.actionsFor(j.company)}
                    trigger={<DotsThree size={16} weight="bold" />}
                    items={[
                      {
                        label: t.applications.editItem,
                        icon: <PencilSimple size={16} />,
                        disabled: editing !== null,
                        onSelect: () => {
                          setFormError(null)
                          setEditing({ id: j.id, draft: toDraft(j) })
                        },
                      },
                      ...(aiEnabled
                        ? [
                            {
                              label: t.applications.tailorItem,
                              icon: <Sparkle size={16} />,
                              disabled: tailoring !== null || editing !== null,
                              onSelect: () => startTailoring(j),
                            },
                          ]
                        : []),
                      { separator: true },
                      { label: t.applications.deleteItem, icon: <Trash size={16} />, danger: true, onSelect: () => void remove(j) },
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
