import { useId } from 'react'
import { themeLabel } from './themes'

/** A gallery of themes as radio buttons, each with a picture of the sample CV in it. */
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
  const name = useId()
  return (
    <div className="theme-grid" role="radiogroup" aria-label={label}>
      {themes.map((theme) => (
        <label key={theme} className="theme-card" data-selected={theme === value || undefined}>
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
      ))}
    </div>
  )
}
