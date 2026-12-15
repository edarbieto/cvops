import { useState, type ChangeEvent, type FormEvent } from 'react'
import { ApiError, importCv, validateYaml, type RenderDiagnostic } from './api'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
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
      const res = await importCv(title.trim(), locale, content)
      navigate(`/cvs/${res.cv.id}`)
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'CONTENT_TOO_LARGE' ? 'The YAML is larger than 256 KB.' : (err as Error).message)
      setBusy(false)
    }
  }

  const problems = report && countProblems(report)
  return (
    <form className="import-cv" onSubmit={onImport} aria-label="Import a rendercv YAML">
      <div className="row">
        <strong>Import a rendercv YAML</strong>
        <input type="file" accept=".yaml,.yml,text/yaml,application/yaml" aria-label="YAML file" onChange={onFile} />
      </div>
      <textarea
        aria-label="YAML content"
        placeholder="…or paste the YAML here"
        value={content}
        onChange={(e) => setYaml(e.target.value)}
        spellCheck={false}
      />
      <div className="row">
        <input
          type="text"
          aria-label="Title"
          placeholder="CV title"
          value={title}
          onChange={(e) => setTitle(e.target.value)}
          maxLength={200}
          required
        />
        <select aria-label="Primary language" value={locale} onChange={(e) => setLocale(e.target.value)}>
          {locales.map(([tag, name]) => (
            <option key={tag} value={tag}>
              {name}
            </option>
          ))}
        </select>
        <button type="button" onClick={check} disabled={busy || !content.trim()}>
          Check
        </button>
        <button type="submit" disabled={busy || !content.trim() || !title.trim()}>
          {problems?.errors ? `Import with ${problems.errors} error${problems.errors === 1 ? '' : 's'}` : 'Import'}
        </button>
        <button type="button" onClick={onClose}>
          Cancel
        </button>
      </div>
      {report && (
        <div className="report" role="region" aria-label="Validation report">
          <ProblemsList diagnostics={report} />
        </div>
      )}
      {problems?.errors ? (
        <p className="muted">The CV is imported as a draft; fix the errors in the editor before saving a version.</p>
      ) : null}
      {error && <p className="alert danger">{error}</p>}
    </form>
  )
}
