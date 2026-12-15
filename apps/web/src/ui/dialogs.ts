import { createContext, useContext, type ReactNode } from 'react'

export type ConfirmOptions = {
  title: string
  body?: ReactNode
  confirmLabel: string
  cancelLabel?: string
  /** A destructive action: red button. */
  danger?: boolean
  /** The user must type this text (e.g. the CV title) before confirming. */
  typeToConfirm?: string
}

export type PromptOptions = {
  title: string
  label: string
  initial?: string
  placeholder?: string
  confirmLabel: string
  maxLength?: number
}

export type Request = { id: number } & (
  | { kind: 'confirm'; options: ConfirmOptions; resolve: (ok: boolean) => void }
  | { kind: 'prompt'; options: PromptOptions; resolve: (value: string | null) => void }
)

export type DialogApi = {
  confirm: (options: ConfirmOptions) => Promise<boolean>
  prompt: (options: PromptOptions) => Promise<string | null>
}

export const DialogContext = createContext<DialogApi | null>(null)

export function useDialog(): DialogApi {
  const api = useContext(DialogContext)
  if (!api) throw new Error('useDialog needs a <DialogProvider>')
  return api
}

