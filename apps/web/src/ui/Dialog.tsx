import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useT } from '../i18n/i18n'
import { DialogContext, type ChoiceOptions, type ChoiceResult, type DialogApi, type Request } from './dialogs'

/**
 * In-app replacement for window.confirm() and window.prompt() (Ink design system).
 * Built on the native <dialog> element: modal, focus kept inside, Esc cancels, and it
 * sits in the top layer above everything else.
 */
export function DialogProvider({ children }: { children: ReactNode }) {
  const [request, setRequest] = useState<Request | null>(null)

  const next = useRef(0)
  const api = useMemo<DialogApi>(
    () => ({
      confirm: (options) =>
        new Promise<boolean>((resolve) => setRequest({ id: ++next.current, kind: 'confirm', options, resolve })),
      prompt: (options) =>
        new Promise<string | null>((resolve) =>
          setRequest({ id: ++next.current, kind: 'prompt', options, resolve: (r) => resolve(r ? r.text : null) }),
        ),
      promptChoice: (options) =>
        new Promise<ChoiceResult | null>((resolve) => setRequest({ id: ++next.current, kind: 'prompt', options, resolve })),
    }),
    [],
  )

  return (
    <DialogContext.Provider value={api}>
      {children}
      {request && <DialogView key={request.id} request={request} onClose={() => setRequest(null)} />}
    </DialogContext.Provider>
  )
}

function DialogView({ request, onClose }: { request: Request; onClose: () => void }) {
  const t = useT()
  const ref = useRef<HTMLDialogElement>(null)
  const choices = request.kind === 'prompt' && 'choices' in request.options ? (request.options as ChoiceOptions) : null
  const [choice, setChoice] = useState(choices ? (choices.choice ?? choices.choices[0]?.value ?? '') : '')
  const picked = choices?.choices.find((c) => c.value === choice)
  const [text, setText] = useState(
    request.kind === 'prompt' ? (request.options.initial ?? picked?.text ?? '') : '',
  )
  const done = useRef(false)

  /** A choice's text replaces the field unless the user typed their own. */
  function pick(value: string) {
    const next = choices?.choices.find((c) => c.value === value)
    if (text.trim() === '' || text === (picked?.text ?? '')) setText(next?.text ?? '')
    setChoice(value)
  }

  function finish(ok: boolean) {
    if (done.current) return
    done.current = true
    if (request.kind === 'confirm') request.resolve(ok)
    else request.resolve(ok ? { text: text.trim(), choice } : null)
    ref.current?.close()
    onClose()
  }

  useEffect(() => {
    ref.current?.showModal()
  }, [])

  const { options } = request
  const needed = request.kind === 'confirm' ? request.options.typeToConfirm : undefined
  const canConfirm = request.kind === 'prompt' ? text.trim() !== '' : !needed || text.trim() === needed.trim()

  return (
    <dialog
      ref={ref}
      className="ink-dialog"
      role={request.kind === 'confirm' && request.options.danger ? 'alertdialog' : 'dialog'}
      aria-labelledby="ink-dialog-title"
      aria-describedby={request.kind === 'confirm' && request.options.body ? 'ink-dialog-text' : undefined}
      onCancel={(e) => {
        e.preventDefault()
        finish(false)
      }}
      onClick={(e) => {
        if (e.target === ref.current) finish(false) // a click on the backdrop
      }}
    >
      <form
        method="dialog"
        onSubmit={(e) => {
          e.preventDefault()
          if (canConfirm) finish(true)
        }}
      >
        <div className="ink-dialog-body">
          <h2 id="ink-dialog-title">{options.title}</h2>
          {request.kind === 'confirm' && request.options.body && <div className="ink-dialog-text" id="ink-dialog-text">{request.options.body}</div>}
          {choices && (
            <label className="field">
              <span>{choices.choiceLabel}</span>
              <select value={choice} onChange={(e) => pick(e.target.value)}>
                {choices.choices.map((c) => (
                  <option key={c.value} value={c.value}>
                    {c.label}
                  </option>
                ))}
              </select>
            </label>
          )}
          {picked?.hint && <div className="ink-dialog-text">{picked.hint}</div>}
          {request.kind === 'prompt' && (
            <label className="field">
              <span>{request.options.label}</span>
              <input autoFocus value={text} placeholder={request.options.placeholder} maxLength={request.options.maxLength} onChange={(e) => setText(e.target.value)} />
            </label>
          )}
          {needed && (
            <label className="field">
              <span>
                {t.dialogs.typeToConfirm(needed).map((part, i) => (i === 1 ? <b key={i}>{part}</b> : part))}
              </span>
              <input autoFocus autoComplete="off" spellCheck={false} value={text} onChange={(e) => setText(e.target.value)} />
            </label>
          )}
        </div>
        <div className="ink-dialog-foot">
          <button type="button" onClick={() => finish(false)} autoFocus={request.kind === 'confirm' && !needed && request.options.danger}>
            {(request.kind === 'confirm' && request.options.cancelLabel) || t.common.cancel}
          </button>
          <button
            type="submit"
            className={request.kind === 'confirm' && request.options.danger ? 'danger' : 'primary'}
            disabled={!canConfirm}
            autoFocus={request.kind === 'confirm' && !needed && !request.options.danger}
          >
            {options.confirmLabel}
          </button>
        </div>
      </form>
    </dialog>
  )
}
