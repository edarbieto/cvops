import { CircleNotch, Code, DownloadSimple, FilePdf, FileText, Globe, Image } from '@phosphor-icons/react'
import { useState, type ReactNode } from 'react'
import { ApiError, EXPORT_FORMATS, requestExport, type ExportFormat } from './api'
import { waitForTask } from './tasks'
import Menu from './ui/Menu'
import { useToast } from './ui/toasts'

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

function message(err: unknown): string {
  if (err instanceof ApiError && err.code === 'CV_INVALID') return 'Fix the YAML errors before exporting.'
  return err instanceof Error ? err.message : String(err)
}

export default function ExportMenu({ cvId, locale, version, before, label = 'Export' }: Props) {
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
      else toast({ kind: 'error', title: 'Export failed', description: task.error ?? undefined })
    } catch (err) {
      toast({ kind: 'error', title: 'Export failed', description: message(err) })
    } finally {
      setBusy(null)
    }
  }

  return (
    <Menu
      disabled={busy !== null}
      trigger={
        <>
          {busy ? <CircleNotch size={16} className="spin" /> : <DownloadSimple size={16} />}
          {busy ? `Exporting ${LABELS[busy].split(' ')[0]}…` : label}
        </>
      }
      items={[
        { heading: version === 'draft' ? 'Export draft' : `Export v${version}` },
        ...EXPORT_FORMATS.map((f) => ({ label: LABELS[f], icon: ICONS[f], onSelect: () => void run(f) })),
      ]}
    />
  )
}
