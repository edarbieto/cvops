import { RangeSetBuilder } from '@codemirror/state'
import { Decoration, EditorView, ViewPlugin, type DecorationSet, type ViewUpdate } from '@codemirror/view'

// Indentation, then an optional list dash, then an optional short key: wrapped rows line up
// with the text after them ("  - Built…" continues under "Built", "summary: Led…" under "Led").
const LEAD = /^(\s*)(- )?([\w-]{1,24}: (?=\S))?/

function decorate(view: EditorView): DecorationSet {
  const builder = new RangeSetBuilder<Decoration>()
  for (const { from, to } of view.visibleRanges) {
    for (let pos = from; pos <= to; ) {
      const line = view.state.doc.lineAt(pos)
      const width = LEAD.exec(line.text)?.[0].length ?? 0
      if (width > 0) {
        builder.add(
          line.from,
          line.from,
          Decoration.line({ attributes: { style: `padding-left: calc(${width}ch + 6px); text-indent: -${width}ch` } }),
        )
      }
      pos = line.to + 1
    }
  }
  return builder.finish()
}

/** With line wrapping on, continuation rows keep the indentation of the line they belong to. */
export const hangingIndent = ViewPlugin.fromClass(
  class {
    decorations: DecorationSet
    constructor(view: EditorView) {
      this.decorations = decorate(view)
    }
    update(u: ViewUpdate) {
      if (u.docChanged || u.viewportChanged || u.geometryChanged) this.decorations = decorate(u.view)
    }
  },
  { decorations: (p) => p.decorations },
)
