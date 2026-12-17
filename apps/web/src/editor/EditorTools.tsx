import { TextIndent } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'
import WrapButton from './WrapButton'

/** Right side of the YAML pane's tab bar: format the document and toggle word wrap. */
export default function EditorTools({ onFormat }: { onFormat: () => void }) {
  const t = useT()
  return (
    <span className="editor-tools">
      <button type="button" className="ghost sm" onClick={onFormat} title={t.editor.formatTitle}>
        <TextIndent size={14} />
        <span className="tool-label">{t.editor.format}</span>
      </button>
      <WrapButton />
    </span>
  )
}
