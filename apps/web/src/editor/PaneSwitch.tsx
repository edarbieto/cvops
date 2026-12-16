import { Eye, PencilSimple } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'

export type Pane = 'edit' | 'preview'

type Props = {
  value: Pane
  onChange: (p: Pane) => void
  /** Icons only, in the page header: shown instead of the full-width switch on short screens. */
  inHead?: boolean
}

/** Phones show one pane of the workspace at a time; this picks it. Hidden on wider screens
 * (phone.css), where both panes are side by side. */
export default function PaneSwitch({ value, onChange, inHead = false }: Props) {
  const t = useT()
  const options: [Pane, string, typeof Eye][] = [
    ['edit', t.editor.tabsEditor, PencilSimple],
    ['preview', t.editor.tabPreview, Eye],
  ]
  return (
    <div className={inHead ? 'pane-switch head-switch' : 'pane-switch'} role="group" aria-label={t.editor.paneSwitch}>
      {options.map(([pane, label, Icon]) => (
        <button
          key={pane}
          type="button"
          aria-pressed={value === pane}
          title={inHead ? label : undefined}
          onClick={() => onChange(pane)}
        >
          <Icon size={16} />
          {inHead ? <span className="sr-only">{label}</span> : label}
        </button>
      ))}
    </div>
  )
}
