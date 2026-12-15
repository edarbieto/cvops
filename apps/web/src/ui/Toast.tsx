import { CheckCircle, Info, WarningCircle, X } from '@phosphor-icons/react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { ToastContext, type Item, type ToastOptions } from './toasts'

/**
 * Toasts report results (Ink design system): bottom-right, gone after 5 s; errors stay
 * until closed; hovering or focusing one keeps it. `inverse` announces background work
 * that finished.
 */
const LIFETIME_MS = 5000
const MAX_VISIBLE = 4

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<Item[]>([])
  const next = useRef(0)

  const dismiss = useCallback((id: number) => setItems((all) => all.filter((t) => t.id !== id)), [])
  const toast = useCallback((t: ToastOptions) => {
    const id = ++next.current
    setItems((all) => [...all, { ...t, id }].slice(-MAX_VISIBLE))
  }, [])

  return (
    <ToastContext.Provider value={toast}>
      {children}
      <div className="ink-toasts" role="region" aria-label="Notifications" aria-live="polite">
        {items.map((t) => (
          <ToastView key={t.id} item={t} onDismiss={() => dismiss(t.id)} />
        ))}
      </div>
    </ToastContext.Provider>
  )
}

const ICONS = { success: CheckCircle, error: WarningCircle, info: Info, inverse: Info }

function ToastView({ item, onDismiss }: { item: Item; onDismiss: () => void }) {
  const kind = item.kind ?? 'success'
  const [paused, setPaused] = useState(false)

  useEffect(() => {
    if (kind === 'error' || paused) return
    const timer = window.setTimeout(onDismiss, LIFETIME_MS)
    return () => window.clearTimeout(timer)
  }, [kind, paused, onDismiss])

  const Icon = ICONS[kind]
  return (
    <div
      className={`ink-toast ${kind}`}
      role={kind === 'error' ? 'alert' : 'status'}
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onFocus={() => setPaused(true)}
      onBlur={() => setPaused(false)}
    >
      <Icon size={16} className="ink-toast-icon" aria-hidden />
      <div className="ink-toast-text">
        <div className="ink-toast-title">{item.title}</div>
        {(item.description || item.action) && (
          <div className="ink-toast-desc">
            {item.description}
            {item.action && (
              <>
                {item.description ? ' · ' : null}
                <button
                  type="button"
                  className="ink-toast-action"
                  onClick={() => {
                    item.action!.onClick()
                    onDismiss()
                  }}
                >
                  {item.action.label}
                </button>
              </>
            )}
          </div>
        )}
      </div>
      <button type="button" className="ghost sm icon ink-toast-close" aria-label="Dismiss" onClick={onDismiss}>
        <X size={14} />
      </button>
    </div>
  )
}
