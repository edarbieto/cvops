import { useEffect, useId, useLayoutEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react'

/**
 * A button that opens a list of actions (Ink design system): Esc, a click outside or
 * choosing an item closes it; arrow keys move between items.
 */
export type MenuItem =
  | {
      label: string
      icon?: ReactNode
      onSelect: () => void
      danger?: boolean
      disabled?: boolean
      /** Right-aligned extra, e.g. a locale tag or a shortcut. */
      hint?: ReactNode
    }
  | { separator: true }
  /** A caption; `plain` keeps its case (e.g. an email). */
  | { heading: string; plain?: boolean }

type Props = {
  /** Contents of the trigger button. */
  trigger: ReactNode
  /** Accessible name when the trigger has only an icon. */
  label?: string
  items: MenuItem[]
  /** Classes of the trigger button, e.g. "icon" or "ghost". */
  className?: string
  disabled?: boolean
  align?: 'start' | 'end'
}

export default function Menu({ trigger, label, items, className, disabled, align = 'end' }: Props) {
  const [open, setOpen] = useState(false)
  const root = useRef<HTMLSpanElement>(null)
  const list = useRef<HTMLDivElement>(null)
  const id = useId()
  // Fixed to the viewport so scrolling or overflow-hidden parents (the version list) never clip it.
  const [place, setPlace] = useState<CSSProperties>({ visibility: 'hidden' })

  useLayoutEffect(() => {
    if (!open) return
    const trigger = root.current?.querySelector('button')?.getBoundingClientRect()
    const menu = list.current?.getBoundingClientRect()
    if (!trigger || !menu) return
    const gap = 4
    const below = trigger.bottom + gap + menu.height <= window.innerHeight - 8
    const top = below ? trigger.bottom + gap : Math.max(8, trigger.top - gap - menu.height)
    const left =
      align === 'end'
        ? Math.max(8, trigger.right - menu.width)
        : Math.min(trigger.left, window.innerWidth - menu.width - 8)
    setPlace({ top, left })
  }, [open, align])

  useEffect(() => {
    if (!open) return
    list.current?.querySelector<HTMLButtonElement>('[role="menuitem"]:not(:disabled)')?.focus()
    const onDown = (e: PointerEvent) => {
      if (!root.current?.contains(e.target as Node)) setOpen(false)
    }
    // A fixed menu would drift from its button: close it when the page scrolls or resizes.
    const close = (e: Event) => {
      if (!list.current?.contains(e.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', onDown)
    window.addEventListener('scroll', close, true)
    window.addEventListener('resize', close)
    return () => {
      document.removeEventListener('pointerdown', onDown)
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('resize', close)
    }
  }, [open])

  function onKeyDown(e: React.KeyboardEvent) {
    if (e.key === 'Escape') {
      setOpen(false)
      root.current?.querySelector<HTMLButtonElement>('button')?.focus()
      return
    }
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
    e.preventDefault()
    const all = [...(list.current?.querySelectorAll<HTMLButtonElement>('[role="menuitem"]:not(:disabled)') ?? [])]
    const at = all.indexOf(document.activeElement as HTMLButtonElement)
    all[(at + (e.key === 'ArrowDown' ? 1 : all.length - 1)) % all.length]?.focus()
  }

  return (
    <span className="ink-menu" ref={root} onKeyDown={onKeyDown}>
      <button
        type="button"
        className={className}
        aria-label={label}
        aria-haspopup="menu"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        disabled={disabled}
        onClick={() => {
          setPlace({ visibility: 'hidden' })
          setOpen((o) => !o)
        }}
      >
        {trigger}
      </button>
      {open && (
        <div className="ink-menu-list" role="menu" id={id} ref={list} style={place}>
          {items.map((item, n) =>
            'separator' in item ? (
              <div key={n} className="ink-menu-sep" role="separator" />
            ) : 'heading' in item ? (
              <div key={n} className={`ink-menu-heading${item.plain ? ' plain' : ''}`}>
                {item.heading}
              </div>
            ) : (
              <button
                key={n}
                type="button"
                role="menuitem"
                className={item.danger ? 'danger-item' : undefined}
                disabled={item.disabled}
                onClick={() => {
                  setOpen(false)
                  item.onSelect()
                }}
              >
                {item.icon}
                <span className="ink-menu-label">{item.label}</span>
                {item.hint && <span className="ink-menu-hint">{item.hint}</span>}
              </button>
            ),
          )}
        </div>
      )}
    </span>
  )
}
