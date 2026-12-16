import { CircleNotch, Code, DownloadSimple, FilePdf, FileText, Globe, Image } from '@phosphor-icons/react'
import { useState, type ReactNode } from 'react'
import { ApiError, EXPORT_FORMATS, requestExport, type ExportFormat } from './api'
import type { Messages } from './i18n/en'
import { errorText, useT } from './i18n/i18n'
import { waitForTask } from './tasks'
import { useOnline } from './ui/online'
import Menu from './ui/Menu'
import { useToast } from './ui/toasts'

type Props = {
  cvId: string
  locale: string
  version: number | 'draft'
  /** Runs before the request, e.g. to save pending draft edits; false cancels. */
  before?: () => Promise<boolean>
  /** Button text, "Export" by default. */
  label?: string
}

const ICONS: Record<ExportFormat, ReactNode> = {
  pdf: <FilePdf size={16} />,
  png: <Image size={16} />,
  typst: <Code size={16} />,
  markdown: <FileText size={16} />,
  html: <Globe size={16} />,
}

function download(url: string) {
  const a = document.createElement('a')
  a.href = url
  a.download = ''
  document.body.append(a)
  a.click()
  a.remove()
}

function message(t: Messages, err: unknown): string {
  if (err instanceof ApiError && err.code === 'CV_INVALID') return t.exportMenu.fixFirst
  return errorText(t, err)
}

export default function ExportMenu({ cvId, locale, version, before, label }: Props) {
  const t = useT()
  const online = useOnline()
  const [busy, setBusy] = useState<ExportFormat | null>(null)
  const toast = useToast()

  async function run(format: ExportFormat) {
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
      else toast({ kind: 'error', title: t.exportMenu.failed, description: task.error ?? undefined })
    } catch (err) {
      toast({ kind: 'error', title: t.exportMenu.failed, description: message(t, err) })
    } finally {
      setBusy(null)
    }
  }

  return (
    <Menu
      disabled={busy !== null || !online}
      trigger={
        <>
          {busy ? <CircleNotch size={16} className="spin" /> : <DownloadSimple size={16} />}
          <span className="export-label">
            {busy ? t.exportMenu.exporting(t.exportMenu.formats[busy][0]) : (label ?? t.exportMenu.export)}
          </span>
        </>
      }
      items={[
        { heading: version === 'draft' ? t.exportMenu.exportDraft : t.exportMenu.exportVersion(version) },
        ...EXPORT_FORMATS.map((f) => ({ label: t.exportMenu.formats[f][1], icon: ICONS[f], onSelect: () => void run(f) })),
      ]}
    />
  )
}
