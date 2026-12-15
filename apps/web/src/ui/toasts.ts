import { createContext, useContext, type ReactNode } from 'react'

export type ToastKind = 'success' | 'error' | 'info' | 'inverse'

export type ToastOptions = {
  kind?: ToastKind
  title: string
  description?: ReactNode
  action?: { label: string; onClick: () => void }
}

export type Item = ToastOptions & { id: number }

export const ToastContext = createContext<((t: ToastOptions) => void) | null>(null)

export function useToast(): (t: ToastOptions) => void {
  const toast = useContext(ToastContext)
  if (!toast) throw new Error('useToast needs a <ToastProvider>')
  return toast
}

