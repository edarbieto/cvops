import { yaml } from '@codemirror/lang-yaml'
import { MergeView } from '@codemirror/merge'
import { EditorState } from '@codemirror/state'
import { EditorView, lineNumbers } from '@codemirror/view'
import { useEffect, useRef } from 'react'
import { inkHighlighting } from './highlight'

const readOnly = [
  lineNumbers(),
  yaml(),
  inkHighlighting,
  EditorState.readOnly.of(true),
  EditorView.editable.of(false),
  EditorView.theme({
    '&': { fontSize: 'var(--text-sm)', backgroundColor: 'var(--bg)', color: 'inherit' },
    '.cm-scroller': { fontFamily: 'var(--font-mono)' },
    '.cm-gutters': { backgroundColor: 'var(--bg)', color: 'var(--fg-muted)', borderRight: '1px solid var(--border)' },
    '.cm-collapsedLines': {
      background: 'var(--bg-subtle)',
      color: 'var(--fg-muted)',
      borderBlock: '1px solid var(--border)',
      fontFamily: 'var(--font-mono)',
      fontSize: 'var(--text-sm)',
    },
    '.cm-collapsedLines:hover': { background: 'var(--border)', color: 'var(--fg)' },
  }),
]

const side = (name: string) => EditorView.contentAttributes.of({ tabindex: '0', 'aria-label': `${name} (YAML, read-only)` })

/** Side-by-side, read-only YAML diff; unchanged stretches are collapsed like `git diff`. */
export default function DiffView({ before, after }: { before: string; after: string }) {
  const host = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const view = new MergeView({
      parent: host.current!,
      // Read-only sides are not editable, so give each a Tab stop and a name: keyboard
      // users can then scroll them.
      a: { doc: before, extensions: [readOnly, side('Before')] },
      b: { doc: after, extensions: [readOnly, side('After')] },
      collapseUnchanged: { margin: 3, minSize: 6 },
      gutter: true,
      highlightChanges: true,
    })
    return () => view.destroy()
  }, [before, after])
  return <div className="diff" ref={host} />
}
