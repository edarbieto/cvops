import { defaultKeymap, history, historyKeymap, indentWithTab } from '@codemirror/commands'
import { yaml } from '@codemirror/lang-yaml'
import { bracketMatching, indentOnInput } from '@codemirror/language'
import { lintGutter, setDiagnostics } from '@codemirror/lint'
import { highlightSelectionMatches, searchKeymap } from '@codemirror/search'
import { Compartment, EditorState } from '@codemirror/state'
import {
  drawSelection,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  keymap,
  lineNumbers,
} from '@codemirror/view'
import { useEffect, useId, useRef } from 'react'
import { useT } from '../i18n/i18n'
import type { RenderDiagnostic } from '../api'
import { toEditorDiagnostics } from './diagnostics'
import { hangingIndent } from './hangingIndent'
import { inkHighlighting } from './highlight'
import { indentAfterKey, loadSchema, schemaSupport } from './schema'
import { useWrap } from './wrap'

const theme = EditorView.theme({
  '&': { height: '100%', fontSize: 'var(--text-md)', backgroundColor: 'var(--bg)', color: 'inherit' },
  '.cm-scroller': { fontFamily: 'var(--font-mono)' },
  '.cm-gutters': { backgroundColor: 'var(--bg)', color: 'var(--fg-muted)', borderRight: '1px solid var(--border)' },
  '.cm-activeLine': { backgroundColor: 'color-mix(in srgb, var(--fg) 4%, transparent)' },
  '.cm-activeLineGutter': { backgroundColor: 'var(--bg-subtle)' },
  '.cm-selectionBackground, &.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground': {
    backgroundColor: 'color-mix(in srgb, var(--fg) 22%, transparent)',
  },
  '.cm-content ::selection': { backgroundColor: 'transparent' },
  '&.cm-focused': { outline: 'none' },
  // CodeMirror's defaults are light-only: a black caret and pale tooltips and panels.
  '.cm-cursor, .cm-dropCursor': { borderLeftColor: 'var(--fg)' },
  '.cm-tooltip': {
    backgroundColor: 'var(--bg)',
    color: 'var(--fg)',
    border: '1px solid var(--border-strong)',
    boxShadow: 'var(--overlay-shadow)',
    fontFamily: 'var(--font-sans)',
  },
  '.cm-diagnostic': { padding: '6px 10px' },
  '.cm-diagnostic-error': { borderLeftColor: 'var(--danger)' },
  '.cm-diagnostic-warning': { borderLeftColor: 'var(--warning)' },
  '.cm-tooltip-autocomplete > ul': { fontFamily: 'var(--font-mono)', maxHeight: '16em' },
  '.cm-tooltip-autocomplete > ul > li': { padding: '2px 8px' },
  '.cm-completionDetail': { marginLeft: '1em', fontStyle: 'normal', color: 'var(--fg-muted)' },
  '.cm-tooltip-autocomplete > ul > li[aria-selected] .cm-completionDetail': { color: 'inherit' },
  '.cm-completionMatchedText': { textDecoration: 'none', fontWeight: 'var(--weight-semibold)' },
  '.cm-tooltip.cm-completionInfo': { padding: '6px 10px', maxWidth: '24rem', lineHeight: 1.45 },
  '.cm-schema-hover': { padding: '6px 10px', maxWidth: '28rem', lineHeight: 1.45 },
  '.cm-schema-hover-head': { color: 'var(--fg-muted)' },
  '.cm-schema-hover-head code': { color: 'var(--fg)', fontWeight: 'var(--weight-semibold)' },
  '.cm-schema-hover p': { margin: '4px 0 0' },
  '.cm-schema-hover-examples': { color: 'var(--fg-muted)' },
  '.cm-completionInfo': { whiteSpace: 'pre-line' },
  '.cm-schema-hover code, .cm-completionInfo code': { fontFamily: 'var(--font-mono)', fontSize: '0.92em' },
  '.cm-tooltip-autocomplete > ul > li[aria-selected]': { backgroundColor: 'var(--bg-inverse)', color: 'var(--fg-inverse)' },
  '.cm-panels': { backgroundColor: 'var(--bg-subtle)', color: 'var(--fg)' },
  '.cm-panels-top': { borderBottom: '1px solid var(--border)' },
  '.cm-panels-bottom': { borderTop: '1px solid var(--border)' },
  '.cm-panel input, .cm-panel button': { color: 'var(--fg)', backgroundColor: 'var(--bg)', backgroundImage: 'none', border: '1px solid var(--border-control)' },
  '.cm-searchMatch': { backgroundColor: 'color-mix(in srgb, var(--warning) 30%, transparent)' },
  '.cm-searchMatch-selected': { backgroundColor: 'color-mix(in srgb, var(--warning) 55%, transparent)' },
})

/** Imperative handle for changes made outside the editor (the form view). */
export type EditorApi = {
  replace: (text: string) => void
  /** The editor's text now. */
  text: () => string
  /** Moves the cursor to a 1-based line (and column) and scrolls it into view. */
  goTo: (line: number, column?: number) => void
}

/** Smallest single change turning `a` into `b` (common prefix/suffix). */
function minimalChange(a: string, b: string) {
  let start = 0
  while (start < a.length && start < b.length && a[start] === b[start]) start++
  let endA = a.length
  let endB = b.length
  while (endA > start && endB > start && a[endA - 1] === b[endB - 1]) {
    endA--
    endB--
  }
  return { from: start, to: endA, insert: b.slice(start, endB) }
}

type Props = {
  /** Initial content; remount the component (change its key) to replace it. */
  initial: string
  onChange: (content: string) => void
  diagnostics: RenderDiagnostic[]
  label: string
  onReady?: (api: EditorApi) => void
  /** Shown, selectable and searchable, but not editable (a saved version's base). */
  readOnly?: boolean
}

/** Long lines soft-wrap by the account's word wrap preference (see WrapButton). */
export default function YamlEditor({ initial, onChange, diagnostics, label, onReady, readOnly = false }: Props) {
  const [wrap] = useWrap()
  const host = useRef<HTMLDivElement>(null)
  const hintId = useId()
  const t = useT()
  const view = useRef<EditorView | null>(null)
  const wrapping = useRef(new Compartment())
  const onChangeRef = useRef(onChange)
  useEffect(() => {
    onChangeRef.current = onChange
  }, [onChange])

  useEffect(() => {
    const v = new EditorView({
      parent: host.current!,
      state: EditorState.create({
        doc: initial,
        extensions: [
          lineNumbers(),
          highlightActiveLineGutter(),
          highlightActiveLine(),
          drawSelection(),
          history(),
          indentOnInput(),
          bracketMatching(),
          highlightSelectionMatches(),
          inkHighlighting,
          yaml(),
          lintGutter(),
          schemaSupport({ examples: t.editor.schemaExamples }),
          EditorState.tabSize.of(2),
          EditorState.readOnly.of(readOnly),
          EditorState.phrases.of(t.editorPhrases),
          keymap.of([{ key: 'Enter', run: indentAfterKey }, ...defaultKeymap, ...historyKeymap, ...searchKeymap, indentWithTab]),
          EditorView.contentAttributes.of({ 'aria-label': label, 'aria-describedby': hintId, tabindex: '0', spellcheck: 'false' }),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) onChangeRef.current(u.state.doc.toString())
          }),
          theme,
          wrapping.current.of(wrap ? [EditorView.lineWrapping, hangingIndent] : []),
        ],
      }),
    })
    view.current = v
    void loadSchema() // ready before the first suggestion
    onReady?.({
      replace(text) {
        const current = v.state.doc.toString()
        if (current !== text) v.dispatch({ changes: minimalChange(current, text) })
      },
      text: () => v.state.doc.toString(),
      goTo(line, column) {
        const l = v.state.doc.line(Math.min(Math.max(line, 1), v.state.doc.lines))
        const pos = Math.min(l.from + Math.max((column ?? 1) - 1, 0), l.to)
        v.dispatch({ selection: { anchor: pos }, effects: EditorView.scrollIntoView(pos, { y: 'center' }) })
        v.focus()
      },
    })
    return () => v.destroy()
    // The editor owns its document after mount; `initial` is read once by design.
  }, []) // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    view.current?.dispatch({ effects: wrapping.current.reconfigure(wrap ? [EditorView.lineWrapping, hangingIndent] : []) })
  }, [wrap])

  useEffect(() => {
    const v = view.current
    if (v) v.dispatch(setDiagnostics(v.state, toEditorDiagnostics(v.state.doc, diagnostics)))
  }, [diagnostics])

  return (
    <>
      <div className="editor" ref={host} />
      {/* Tab indents inside the editor (CodeMirror's indentWithTab); its built-in way out: */}
      <span id={hintId} className="sr-only">
        {t.editor.tabHint}
      </span>
    </>
  )
}
