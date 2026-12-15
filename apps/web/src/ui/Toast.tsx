import { CheckCircle, Info, WarningCircle, X } from '@phosphor-icons/react'
import { useCallback, useEffect, useRef, useState, type ReactNode } from 'react'
import { useT } from '../i18n/i18n'
import { ToastContext, type Item, type ToastOptions } from './toasts'

/**
 * Toasts report results (Ink design system): bottom-right, gone after 5 s; errors stay
 * until closed; hovering or focusing one keeps it. `inverse` announces background work
 * that finished.
 */
const LIFETIME_MS = 5000
const MAX_VISIBLE = 4

export function ToastProvider({ children }: { children: ReactNode }) {
  const t = useT()
  const [items, setItems] = useState<Item[]>([])
  const next = useRef(0)

  const dismiss = useCallback((id: number) => setItems((all) => all.filter((item) => item.id !== id)), [])
  const toast = useCallback((options: ToastOptions) => {
    const id = ++next.current
    setItems((all) => [...all, { ...options, id }].slice(-MAX_VISIBLE))
  }, [])

  return (
    <ToastContext.Provider value={toast}>
      {children}
      <div className="ink-toasts" role="region" aria-label={t.toasts.region} aria-live="polite">
        {items.map((item) => (
          <ToastView key={item.id} item={item} dismissLabel={t.toasts.dismiss} onDismiss={() => dismiss(item.id)} />
        ))}
      </div>
    </ToastContext.Provider>
  )
}

const ICONS = { success: CheckCircle, error: WarningCircle, info: Info, inverse: Info }

function ToastView({ item, dismissLabel, onDismiss }: { item: Item; dismissLabel: string; onDismiss: () => void }) {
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
      <button type="button" className="ghost sm icon ink-toast-close" aria-label={dismissLabel} onClick={onDismiss}>
        <X size={14} />
      </button>
    </div>
  )
}
