import { Checks, FileArrowUp, UploadSimple } from '@phosphor-icons/react'
import { useState, type ChangeEvent, type FormEvent } from 'react'
import { ApiError, importCv, validateYaml, type RenderDiagnostic } from './api'
import { countProblems } from './editor/diagnostics'
import ProblemsList from './editor/ProblemsList'
import { formatYaml } from './form/yamlEdit'
import { errorText, useT } from './i18n/i18n'
import { CV_LANGUAGES } from './locales'
import { navigate } from './router'

const MAX_BYTES = 256 * 1024

/** Best-effort `cv.name` for the title suggestion; the engine does the real parsing. */
function cvName(content: string) {
  const m = /^cv:[ \t]*\r?\n(?:(?:[ \t]+.*|[ \t]*)\r?\n)*?[ \t]+name:[ \t]*(['"]?)([^'"\r\n#]+)\1/m.exec(content)
  return m?.[2].trim() ?? ''
}

export default function ImportCv({ onClose }: { onClose: () => void }) {
  const t = useT()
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
      setError(t.importCv.tooLarge)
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
      setError(errorText(t, err))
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
      setError(err instanceof ApiError && err.code === 'CONTENT_TOO_LARGE' ? t.importCv.yamlTooLarge : errorText(t, err))
      setBusy(false)
    }
  }

  const problems = report && countProblems(t, report)
  return (
    <form className="panel" onSubmit={onImport} aria-label={t.importCv.heading}>
      <div className="panel-head">
        <h2>{t.importCv.heading}</h2>
        <span className="muted small">{t.importCv.hint}</span>
      </div>
      <label className="file-pick">
        <FileArrowUp size={16} />
        <span>{t.importCv.chooseFile}</span>
        <input type="file" accept=".yaml,.yml,text/yaml,application/yaml" onChange={onFile} />
      </label>
      <textarea
        className="code-input"
        aria-label={t.importCv.content}
        placeholder={t.importCv.pastePlaceholder}
        value={content}
        onChange={(e) => setYaml(e.target.value)}
        spellCheck={false}
      />
      <div className="panel-row">
        <label className="field grow">
          <span>{t.common.title}</span>
          <input type="text" placeholder={t.importCv.titlePlaceholder} value={title} onChange={(e) => setTitle(e.target.value)} maxLength={200} required />
        </label>
        <label className="field">
          <span>{t.common.baseLanguage}</span>
          <select value={locale} onChange={(e) => setLocale(e.target.value)}>
            {CV_LANGUAGES.map((tag) => (
              <option key={tag} value={tag}>
                {t.fmt.language(tag)}
              </option>
            ))}
          </select>
        </label>
      </div>
      {report && (
        <div className="report" role="region" aria-label={t.importCv.report}>
          <ProblemsList diagnostics={report} />
        </div>
      )}
      {problems?.errors ? (
        <p className="muted small">{t.importCv.importsAsDraft}</p>
      ) : null}
      {error && <p className="alert danger">{error}</p>}
      <div className="panel-foot">
        <button type="button" onClick={onClose}>
          {t.common.cancel}
        </button>
        <button type="button" onClick={check} disabled={busy || !content.trim()}>
          <Checks size={16} />
          {t.importCv.check}
        </button>
        <button type="submit" className="primary" disabled={busy || !content.trim() || !title.trim()}>
          <UploadSimple size={16} />
          {problems?.errors ? t.importCv.importWithErrors(problems.errors) : t.importCv.import}
        </button>
      </div>
    </form>
  )
}
