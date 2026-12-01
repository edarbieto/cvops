import type { RenderDiagnostic } from '../api'

type Props = {
  diagnostics: RenderDiagnostic[]
  /** When set, problems with a line are buttons that jump to it. */
  onSelect?: (d: RenderDiagnostic) => void
}

/** Errors first, then warnings, each in document order. */
function ordered(diagnostics: RenderDiagnostic[]) {
  const rank = (d: RenderDiagnostic) => (d.severity === 'error' ? 0 : 1)
  return [...diagnostics].sort((a, b) => rank(a) - rank(b) || (a.line ?? 0) - (b.line ?? 0))
}

export default function ProblemsList({ diagnostics, onSelect }: Props) {
  if (diagnostics.length === 0) return <p className="muted problems-empty">No problems found.</p>
  return (
    <ul className="problems">
      {ordered(diagnostics).map((d, i) => {
        const where = d.line ? `Ln ${d.line}${d.column ? `, Col ${d.column}` : ''}` : ''
        const body = (
          <>
            <span className={`sev ${d.severity}`}>{d.severity}</span>
            {where && <span className="where">{where}</span>}
            {d.path && <code className="path">{d.path}</code>}
            <span className="msg">{d.message}</span>
          </>
        )
        return (
          <li key={i}>
            {onSelect && d.line ? (
              <button type="button" onClick={() => onSelect(d)}>
                {body}
              </button>
            ) : (
              <div>{body}</div>
            )}
          </li>
        )
      })}
    </ul>
  )
}
