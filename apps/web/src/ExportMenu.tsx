import { useState } from 'react'
import { ApiError, EXPORT_FORMATS, requestExport, type ExportFormat } from './api'
import { waitForTask } from './tasks'

const LABELS: Record<ExportFormat, string> = {
  pdf: 'PDF',
  png: 'PNG (zip if several pages)',
  typst: 'Typst source',
  markdown: 'Markdown',
  html: 'HTML',
}

type Props = {
  cvId: string
  locale: string
  version: number | 'draft'
  /** Runs before the request, e.g. to save pending draft edits; false cancels. */
  before?: () => Promise<boolean>
  /** Button text, "Export" by default. */
  label?: string
}

function download(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.append(a)
  a.click()
  a.remove()
}

function message(err: unknown): string {
  if (err instanceof ApiError && err.code === 'CV_INVALID') return 'Fix the YAML errors before exporting.'
  return err instanceof Error ? err.message : String(err)
}

export default function ExportMenu({ cvId, locale, version, before, label = 'Export' }: Props) {
  const [busy, setBusy] = useState<ExportFormat | null>(null)
  const [error, setError] = useState<string | null>(null)

  async function run(format: ExportFormat, menu: HTMLDetailsElement | null) {
    menu?.removeAttribute('open')
    setError(null)
    setBusy(format)
    try {
      if (before && !(await before())) return
      const res = await requestExport(cvId, version, locale, format)
      if (res.artifact) {
        download(res.artifact.download_url)
        return
      }
      const task = await waitForTask(res.task_id)
      if (task.status === 'done' && task.download_url) download(task.download_url)
      else setError(task.error ?? 'The export failed.')
    } catch (err) {
      setError(message(err))
    } finally {
      setBusy(null)
    }
  }

  return (
    <span className="export">
      <details className="menu">
        <summary className="button" aria-disabled={busy !== null}>
          {busy ? `Exporting ${LABELS[busy].split(' ')[0]}…` : label}
        </summary>
        <div className="menu-items" role="menu">
          {EXPORT_FORMATS.map((f) => (
            <button
              key={f}
              type="button"
              role="menuitem"
              disabled={busy !== null}
              onClick={(e) => run(f, e.currentTarget.closest('details'))}
            >
              {LABELS[f]}
            </button>
          ))}
        </div>
      </details>
      {error && (
        <span className="export-error" role="alert">
          {error}
        </span>
      )}
    </span>
  )
}
