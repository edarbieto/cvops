import { Eye } from '@phosphor-icons/react'
import { useId, useState } from 'react'
import { useT } from '../i18n/i18n'
import ThemeZoom from './ThemeZoom'
import { themeLabel } from './themes'

/**
 * A gallery of themes as radio buttons, each with a picture of the sample CV in it and a
 * button that shows the picture full screen.
 */
export default function ThemePicker({
  themes,
  value,
  onChange,
  label,
}: {
  themes: string[]
  value: string
  onChange: (theme: string) => void
  label: string
}) {
  const t = useT()
  const name = useId()
  const [zoom, setZoom] = useState<string | null>(null)
  return (
    <>
      <div className="theme-grid" role="radiogroup" aria-label={label}>
        {themes.map((theme) => (
          <div key={theme} className="theme-card" data-selected={theme === value || undefined}>
            <label>
              <input type="radio" className="sr-only" name={name} value={theme} checked={theme === value} onChange={() => onChange(theme)} />
              <img
                src={`/themes/${theme}.png`}
                alt=""
                loading="lazy"
                width={255}
                height={330}
                onError={(e) => (e.currentTarget.style.visibility = 'hidden')}
              />
              <span>{themeLabel(theme)}</span>
            </label>
            <button
              type="button"
              className="icon theme-view"
              aria-label={t.themes.view(themeLabel(theme))}
              title={t.themes.view(themeLabel(theme))}
              onClick={() => setZoom(theme)}
            >
              <Eye size={16} />
            </button>
          </div>
        ))}
      </div>
      {zoom && (
        <ThemeZoom
          theme={zoom}
          chosen={zoom === value}
          onUse={() => {
            onChange(zoom)
            setZoom(null)
          }}
          onClose={() => setZoom(null)}
        />
      )}
    </>
  )
}
