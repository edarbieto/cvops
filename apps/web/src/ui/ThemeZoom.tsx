import { Check, X } from '@phosphor-icons/react'
import { useEffect, useRef, useState } from 'react'
import { useT } from '../i18n/i18n'
import { themeLabel } from './themes'

/**
 * The sample CV in one theme, as large as the window allows. Clicking the page switches
 * between the whole page and its full width. It can open over another dialog: Esc and
 * clicks close only this one.
 */
export default function ThemeZoom({
  theme,
  chosen,
  onUse,
  onClose,
}: {
  theme: string
  chosen: boolean
  onUse: () => void
  onClose: () => void
}) {
  const t = useT()
  const ref = useRef<HTMLDialogElement>(null)
  const [fitWidth, setFitWidth] = useState(false)
  const name = themeLabel(theme)

  useEffect(() => {
    const d = ref.current
    d?.showModal()
    return () => d?.close()
  }, [])

  return (
    <dialog
      ref={ref}
      className="theme-zoom"
      aria-labelledby="theme-zoom-title"
      onCancel={(e) => {
        e.preventDefault()
        e.stopPropagation()
        onClose()
      }}
      onClick={(e) => {
        e.stopPropagation()
        if (e.target === ref.current) onClose()
      }}
    >
      <div className="theme-zoom-bar">
        <h2 id="theme-zoom-title">{name}</h2>
        <span className="spacer" />
        <button type="button" className="primary" onClick={onUse} disabled={chosen}>
          <Check size={16} />
          {chosen ? t.themes.chosen : t.themes.use}
        </button>
        <button type="button" className="ghost icon" aria-label={t.themes.close} title={t.themes.close} onClick={onClose} autoFocus>
          <X size={16} />
        </button>
      </div>
      <div className={`theme-zoom-page${fitWidth ? ' fit-width' : ''}`}>
        <button
          type="button"
          className="theme-zoom-toggle"
          aria-pressed={fitWidth}
          title={fitWidth ? t.themes.fitPage : t.themes.fitWidth}
          onClick={() => setFitWidth((v) => !v)}
        >
          <img src={`/themes/large/${theme}.png`} alt={t.themes.sample(name)} width={1224} height={1584} />
        </button>
      </div>
    </dialog>
  )
}
