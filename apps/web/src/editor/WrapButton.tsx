import { ArrowUDownLeft } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'
import { useWrap } from './wrap'

/**
 * Toggles word wrap, the account preference that every YAML editor and diff follows
 * (YamlEditor, DiffView): place it anywhere and they all change together. The label names
 * what a click does (Unwrap while wrapping), the title the current state.
 */
export default function WrapButton() {
  const t = useT()
  const [wrap, toggle] = useWrap()
  return (
    <button type="button" className="ghost sm" onClick={toggle} title={wrap ? t.editor.wrapOn : t.editor.wrapOff}>
      <ArrowUDownLeft size={14} />
      <span className="tool-label">{wrap ? t.editor.unwrap : t.editor.wrap}</span>
    </button>
  )
}
