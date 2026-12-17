import { yaml } from '@codemirror/lang-yaml'
import { MergeView, unifiedMergeView } from '@codemirror/merge'
import { EditorState } from '@codemirror/state'
import { EditorView, lineNumbers } from '@codemirror/view'
import { useEffect, useRef } from 'react'
import { useT } from '../i18n/i18n'
import { PHONE, useMedia } from '../ui/media'
import { hangingIndent } from './hangingIndent'
import { inkHighlighting } from './highlight'
import { useDiffView } from './diffLayout'
import { useWrap } from './wrap'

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

const side = (label: string, phrases: Record<string, string>) => [
  EditorView.contentAttributes.of({ tabindex: '0', 'aria-label': label }),
  EditorState.phrases.of(phrases),
]

/**
 * Read-only YAML diff; unchanged stretches are collapsed like `git diff`. Side by side,
 * or in one column (deleted lines above the ones that replace them) by the account's
 * preference (see DiffViewButton) and always on a phone. Long lines soft-wrap by the
 * account's word wrap preference, like the editor (see WrapButton).
 */
export default function DiffView({ before, after }: { before: string; after: string }) {
  const t = useT()
  const [wrap] = useWrap()
  const [layout] = useDiffView()
  const host = useRef<HTMLDivElement>(null)
  const narrow = useMedia(PHONE)
  const [beforeLabel, afterLabel, diffLabel] = [t.history.before, t.history.after, t.history.diff]
  useEffect(() => {
    const collapseUnchanged = { margin: 3, minSize: 6 }
    const shown = wrap ? [readOnly, EditorView.lineWrapping, hangingIndent] : readOnly
    if (narrow || layout === 'unified') {
      const view = new EditorView({
        parent: host.current!,
        doc: after,
        extensions: [
          shown,
          side(diffLabel, t.editorPhrases),
          unifiedMergeView({ original: before, mergeControls: false, collapseUnchanged, syntaxHighlightDeletions: true }),
        ],
      })
      return () => view.destroy()
    }
    const view = new MergeView({
      parent: host.current!,
      // Read-only sides are not editable, so give each a Tab stop and a name: keyboard
      // users can then scroll them.
      a: { doc: before, extensions: [shown, side(beforeLabel, t.editorPhrases)] },
      b: { doc: after, extensions: [shown, side(afterLabel, t.editorPhrases)] },
      collapseUnchanged,
      gutter: true,
      highlightChanges: true,
    })
    return () => view.destroy()
  }, [before, after, wrap, layout, beforeLabel, afterLabel, diffLabel, narrow, t.editorPhrases])
  return <div className="diff" ref={host} />
}
