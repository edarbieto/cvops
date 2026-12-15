import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { useT } from '../i18n/i18n'
import { DialogContext, type DialogApi, type Request } from './dialogs'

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
        new Promise<string | null>((resolve) => setRequest({ id: ++next.current, kind: 'prompt', options, resolve })),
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
  const [text, setText] = useState(request.kind === 'prompt' ? (request.options.initial ?? '') : '')
  const done = useRef(false)

  function finish(ok: boolean) {
    if (done.current) return
    done.current = true
    if (request.kind === 'confirm') request.resolve(ok)
    else request.resolve(ok ? text.trim() : null)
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
