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

/** One option of a prompt's select. */
export type PromptChoice = {
  value: string
  label: string
  /** Shown under the select while this option is picked. */
  hint?: ReactNode
  /** Fills the text when picked, unless the user typed something else. */
  text?: string
}

export type ChoiceOptions = PromptOptions & {
  choiceLabel: string
  choices: PromptChoice[]
  /** The value picked at first; the first choice when absent. */
  choice?: string
}

export type ChoiceResult = { text: string; choice: string }

export type Request = { id: number } & (
  | { kind: 'confirm'; options: ConfirmOptions; resolve: (ok: boolean) => void }
  | { kind: 'prompt'; options: PromptOptions | ChoiceOptions; resolve: (value: ChoiceResult | null) => void }
)

export type DialogApi = {
  confirm: (options: ConfirmOptions) => Promise<boolean>
  prompt: (options: PromptOptions) => Promise<string | null>
  /** A prompt with a select above the text, e.g. where to save. */
  promptChoice: (options: ChoiceOptions) => Promise<ChoiceResult | null>
}

export const DialogContext = createContext<DialogApi | null>(null)

export function useDialog(): DialogApi {
  const api = useContext(DialogContext)
  if (!api) throw new Error('useDialog needs a <DialogProvider>')
  return api
}

