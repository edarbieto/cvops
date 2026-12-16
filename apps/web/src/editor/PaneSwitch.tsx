import { Eye, PencilSimple } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'

export type Pane = 'edit' | 'preview'

/** Phones show one pane of the workspace at a time; this picks it. Hidden on wider screens
 * (editor.css), where both panes are side by side. */
export default function PaneSwitch({ value, onChange }: { value: Pane; onChange: (p: Pane) => void }) {
  const t = useT()
  const options: [Pane, string, typeof Eye][] = [
    ['edit', t.editor.tabsEditor, PencilSimple],
    ['preview', t.editor.tabPreview, Eye],
  ]
  return (
    <div className="pane-switch" role="group" aria-label={t.editor.paneSwitch}>
      {options.map(([pane, label, Icon]) => (
        <button key={pane} type="button" aria-pressed={value === pane} onClick={() => onChange(pane)}>
          <Icon size={16} />
          {label}
        </button>
      ))}
    </div>
  )
}
