import type { Text } from '@codemirror/state'
import type { Diagnostic } from '@codemirror/lint'
import type { RenderDiagnostic } from '../api'

const clamp = (n: number, min: number, max: number) => Math.min(Math.max(n, min), max)

/** Maps engine diagnostics (1-based line/column) onto editor offsets. */
export function toEditorDiagnostics(doc: Text, diagnostics: RenderDiagnostic[]): Diagnostic[] {
  return diagnostics.map((d) => {
    const line = doc.line(clamp(d.line ?? 1, 1, doc.lines))
    const from = d.column ? clamp(line.from + d.column - 1, line.from, line.to) : line.from
    let to = line.to
    if (d.end_line) {
      const end = doc.line(clamp(d.end_line, 1, doc.lines))
      to = d.end_column ? clamp(end.from + d.end_column - 1, end.from, end.to) : end.to
    }
    return {
      from,
      to: Math.max(to, from),
      severity: d.severity,
      message: d.path ? `${d.path}: ${d.message}` : d.message,
    }
  })
}

/** Error and warning counts with a short label such as "2 errors, 1 warning". */
export function countProblems(diagnostics: RenderDiagnostic[]) {
  const errors = diagnostics.filter((d) => d.severity === 'error').length
  const warnings = diagnostics.length - errors
  const plural = (n: number, word: string) => `${n} ${word}${n === 1 ? '' : 's'}`
  const parts = [errors && plural(errors, 'error'), warnings && plural(warnings, 'warning')].filter(Boolean)
  return { errors, warnings, label: parts.join(', ') }
}
