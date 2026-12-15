import { Checks, FileArrowUp, UploadSimple } from '@phosphor-icons/react'
import { useState, type ChangeEvent, type FormEvent } from 'react'
import { ApiError, importCv, validateYaml, type RenderDiagnostic } from './api'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
import { formatYaml } from './form/yamlEdit'
import { navigate } from './router'

const MAX_BYTES = 256 * 1024

/** Best-effort `cv.name` for the title suggestion; the engine does the real parsing. */
function cvName(content: string) {
  const m = /^cv:[ \t]*\r?\n(?:(?:[ \t]+.*|[ \t]*)\r?\n)*?[ \t]+name:[ \t]*(['"]?)([^'"\r\n#]+)\1/m.exec(content)
  return m?.[2].trim() ?? ''
}

type Props = {
  locales: readonly (readonly [string, string])[]
  onClose: () => void
}

export default function ImportCv({ locales, onClose }: Props) {
  const [content, setContent] = useState('')
  const [title, setTitle] = useState('')
  const [locale, setLocale] = useState('en')
  const [report, setReport] = useState<RenderDiagnostic[] | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  function setYaml(text: string, fallbackTitle = '') {
    setContent(text)
    setReport(null)
    if (!title.trim()) setTitle(cvName(text) || fallbackTitle)
  }

  async function onFile(e: ChangeEvent<HTMLInputElement>) {
    const file = e.target.files?.[0]
    if (!file) return
    setError(null)
    if (file.size > MAX_BYTES) {
      setError('The file is larger than 256 KB.')
      return
    }
    setYaml(await file.text(), file.name.replace(/\.ya?ml$/i, ''))
  }

  async function check() {
    setBusy(true)
    setError(null)
    try {
      setReport((await validateYaml(content)).diagnostics)
    } catch (err) {
      setError((err as Error).message)
    } finally {
      setBusy(false)
    }
  }

  async function onImport(e: FormEvent) {
    e.preventDefault()
    setBusy(true)
    setError(null)
    try {
      const res = await importCv(title.trim(), locale, formatYaml(content))
      navigate(`/cvs/${res.cv.id}`)
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'CONTENT_TOO_LARGE' ? 'The YAML is larger than 256 KB.' : (err as Error).message)
      setBusy(false)
    }
  }

  const problems = report && countProblems(report)
  return (
    <form className="panel" onSubmit={onImport} aria-label="Import a rendercv YAML">
      <div className="panel-head">
        <h2>Import a rendercv YAML</h2>
        <span className="muted small">Up to 256 KB. Errors can be fixed in the editor afterwards.</span>
      </div>
      <label className="file-pick">
        <FileArrowUp size={16} />
        <span>Choose a .yaml file</span>
        <input type="file" accept=".yaml,.yml,text/yaml,application/yaml" onChange={onFile} />
      </label>
      <textarea
        className="code-input"
        aria-label="YAML content"
        placeholder="…or paste the YAML here"
        value={content}
        onChange={(e) => setYaml(e.target.value)}
        spellCheck={false}
      />
      <div className="panel-row">
        <label className="field grow">
          <span>Title</span>
          <input type="text" placeholder="CV title" value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required />
        </label>
        <label className="field">
          <span>Base language</span>
          <select value={locale} onChange={(e) => setLocale(e.target.value)}>
            {locales.map(([tag, name]) => (
              <option key={tag} value={tag}>
                {name}
              </option>
            ))}
          </select>
        </label>
      </div>
      {report && (
        <div className="report" role="region" aria-label="Validation report">
          <ProblemsList diagnostics={report} />
        </div>
      )}
      {problems?.errors ? (
        <p className="muted small">The CV is imported as a draft; fix the errors in the editor before saving a version.</p>
      ) : null}
      {error && <p className="alert danger">{error}</p>}
      <div className="panel-foot">
        <button type="button" onClick={onClose}>
          Cancel
        </button>
        <button type="button" onClick={check} disabled={busy || !content.trim()}>
          <Checks size={16} />
          Check
        </button>
        <button type="submit" className="primary" disabled={busy || !content.trim() || !title.trim()}>
          <UploadSimple size={16} />
          {problems?.errors ? `Import with ${problems.errors} error${problems.errors === 1 ? '' : 's'}` : 'Import'}
        </button>
      </div>
    </form>
  )
}
