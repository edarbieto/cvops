import { ArrowUDownLeft, TextIndent } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'

/** Right side of the YAML pane's tab bar: format the document and toggle word wrap. */
export default function EditorTools({ wrap, onWrap, onFormat }: { wrap: boolean; onWrap: () => void; onFormat: () => void }) {
  const t = useT()
  return (
    <span className="editor-tools">
      <button type="button" className="ghost sm" onClick={onFormat} title={t.editor.formatTitle}>
        <TextIndent size={14} />
        <span className="tool-label">{t.editor.format}</span>
      </button>
      <WrapButton wrap={wrap} onWrap={onWrap} />
    </span>
  )
}

/** Toggles word wrap: the account preference, shared by every YAML editor and diff. */
export function WrapButton({ wrap, onWrap }: { wrap: boolean; onWrap: () => void }) {
  const t = useT()
  return (
    <button
      type="button"
      className="ghost sm"
      aria-pressed={wrap}
      onClick={onWrap}
      title={wrap ? t.editor.wrapOn : t.editor.wrapOff}
    >
      <ArrowUDownLeft size={14} />
      <span className="tool-label">{t.editor.wrap}</span>
    </button>
  )
}
