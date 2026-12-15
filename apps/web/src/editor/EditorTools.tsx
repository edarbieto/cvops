import { ArrowUDownLeft, TextIndent } from '@phosphor-icons/react'

/** Right side of the YAML pane's tab bar: format the document and toggle word wrap. */
export default function EditorTools({ wrap, onWrap, onFormat }: { wrap: boolean; onWrap: () => void; onFormat: () => void }) {
  return (
    <span className="editor-tools">
      <button type="button" className="ghost sm" onClick={onFormat} title="Re-indent and tidy the YAML (also done when saving)">
        <TextIndent size={14} />
        Format
      </button>
      <button
        type="button"
        className="ghost sm"
        aria-pressed={wrap}
        onClick={onWrap}
        title={wrap ? 'Word wrap is on' : 'Word wrap is off'}
      >
        <ArrowUDownLeft size={14} />
        Wrap
      </button>
    </span>
  )
}
