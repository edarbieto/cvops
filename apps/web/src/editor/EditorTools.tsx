import { ArrowUDownLeft, TextIndent } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'

/** Right side of the YAML pane's tab bar: format the document and toggle word wrap. */
export default function EditorTools({ wrap, onWrap, onFormat }: { wrap: boolean; onWrap: () => void; onFormat: () => void }) {
  const t = useT()
  return (
    <span className="editor-tools">
      <button type="button" className="ghost sm" onClick={onFormat} title={t.editor.formatTitle}>
        <TextIndent size={14} />
        {t.editor.format}
      </button>
      <button
        type="button"
        className="ghost sm"
        aria-pressed={wrap}
        onClick={onWrap}
        title={wrap ? t.editor.wrapOn : t.editor.wrapOff}
      >
        <ArrowUDownLeft size={14} />
        {t.editor.wrap}
      </button>
    </span>
  )
}
