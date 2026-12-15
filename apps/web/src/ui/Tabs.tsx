import { useRef, type ReactNode } from 'react'
import type { TabItem } from './tabPanel'

type Props<T extends string> = {
  /** From useId() in the parent, shared with the panels. */
  idBase: string
  /** Accessible name of the tab list. */
  label: string
  tabs: TabItem<T>[]
  value: T
  onChange: (id: T) => void
  children?: ReactNode
}

/**
 * A tab bar (Ink design system) following the WAI-ARIA tabs pattern: one tab in the Tab
 * order, arrow keys, Home and End move between tabs and select them. `children` sit at
 * the right of the bar, outside the tab list (e.g. the YAML pane tools).
 * Each panel takes `tabPanel(idBase, id)` so tabs and panels point at each other.
 */
export default function Tabs<T extends string>({ idBase, label, tabs, value, onChange, children }: Props<T>) {
  const list = useRef<HTMLDivElement>(null)

  function onKeyDown(e: React.KeyboardEvent) {
    const at = tabs.findIndex((t) => t.id === value)
    const to =
      e.key === 'ArrowRight' ? (at + 1) % tabs.length
      : e.key === 'ArrowLeft' ? (at + tabs.length - 1) % tabs.length
      : e.key === 'Home' ? 0
      : e.key === 'End' ? tabs.length - 1
      : -1
    if (to < 0) return
    e.preventDefault()
    onChange(tabs[to].id)
    list.current?.querySelectorAll<HTMLButtonElement>('[role="tab"]')[to]?.focus()
  }

  return (
    <div className="tabs">
      <div className="tab-list" role="tablist" aria-label={label} ref={list} onKeyDown={onKeyDown}>
        {tabs.map((t) => (
          <button
            key={t.id}
            type="button"
            role="tab"
            id={`${idBase}-tab-${t.id}`}
            // Only the selected panel is sure to be in the page.
            aria-controls={t.id === value ? `${idBase}-panel-${t.id}` : undefined}
            aria-selected={t.id === value}
            tabIndex={t.id === value ? 0 : -1}
            onClick={() => onChange(t.id)}
          >
            {t.label}
          </button>
        ))}
      </div>
      {children}
    </div>
  )
}
