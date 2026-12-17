import { Columns, Rows } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'
import { PHONE, useMedia } from '../ui/media'
import { useDiffView } from './diffLayout'

/**
 * Switches every diff between side by side and one column: the account preference that
 * DiffView follows. The label names what a click does, the title the current view. Not
 * shown on a phone, where diffs are always in one column.
 */
export default function DiffViewButton() {
  const t = useT()
  const [view, toggle] = useDiffView()
  const narrow = useMedia(PHONE)
  if (narrow) return null
  const split = view === 'split'
  return (
    <button type="button" className="ghost sm" onClick={toggle} title={split ? t.editor.diffSplitOn : t.editor.diffUnifiedOn}>
      {split ? <Rows size={14} /> : <Columns size={14} />}
      <span className="tool-label">{split ? t.editor.diffToUnified : t.editor.diffToSplit}</span>
    </button>
  )
}
