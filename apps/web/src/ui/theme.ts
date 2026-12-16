/** Light/dark choice, kept in this browser; without one the system preference applies. */
export type Theme = 'light' | 'dark'

const KEY = 'cvops-theme'

export function storedTheme(): Theme | null {
  const v = localStorage.getItem(KEY)
  return v === 'light' || v === 'dark' ? v : null
}

export function currentTheme(): Theme {
  return storedTheme() ?? (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light')
}

/** --bg of each theme, for the browser and status bar (the theme-color metas in index.html). */
const THEME_COLOR: Record<Theme, string> = { light: '#ffffff', dark: '#000000' }

export function applyTheme(theme: Theme | null) {
  if (theme) {
    localStorage.setItem(KEY, theme)
    document.documentElement.dataset.theme = theme
  } else {
    localStorage.removeItem(KEY)
    delete document.documentElement.dataset.theme
  }
  // Each meta answers one colour scheme; a theme chosen in the app wins over both.
  for (const meta of document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]')) {
    const scheme: Theme = meta.media.includes('dark') ? 'dark' : 'light'
    meta.content = THEME_COLOR[theme ?? scheme]
  }
}
