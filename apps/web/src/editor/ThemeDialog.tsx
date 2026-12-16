import { useEffect, useRef, useState } from 'react'
import { useT } from '../i18n/i18n'
import ThemePicker from '../ui/ThemePicker'
import { useThemes } from '../ui/themes'

/** Picks a new theme for the CV being edited; resolves with null when cancelled. */
export default function ThemeDialog({ current, onClose }: { current: string; onClose: (theme: string | null) => void }) {
  const t = useT()
  const ref = useRef<HTMLDialogElement>(null)
  const themes = useThemes()
  const [theme, setTheme] = useState(current)

  useEffect(() => {
    ref.current?.showModal()
  }, [])

  function finish(value: string | null) {
    ref.current?.close()
    onClose(value)
  }

  return (
    <dialog
      ref={ref}
      className="ink-dialog theme-dialog"
      aria-labelledby="theme-dialog-title"
      aria-describedby="theme-dialog-text"
      onCancel={(e) => {
        e.preventDefault()
        finish(null)
      }}
      onClick={(e) => {
        if (e.target === ref.current) finish(null)
      }}
    >
      <form
        method="dialog"
        onSubmit={(e) => {
          e.preventDefault()
          finish(theme === current ? null : theme)
        }}
      >
        <div className="ink-dialog-body">
          <h2 id="theme-dialog-title">{t.editor.themeTitle}</h2>
          <p className="ink-dialog-text" id="theme-dialog-text">
            {t.editor.themeBody}
          </p>
          {themes ? <ThemePicker themes={themes} value={theme} onChange={setTheme} label={t.editor.themeTitle} /> : <p className="muted">…</p>}
        </div>
        <div className="ink-dialog-foot">
          <button type="button" onClick={() => finish(null)}>
            {t.common.cancel}
          </button>
          <button type="submit" className="primary" disabled={theme === current}>
            {t.editor.themeApply}
          </button>
        </div>
      </form>
    </dialog>
  )
}
