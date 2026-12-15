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

export function applyTheme(theme: Theme | null) {
  if (theme) {
    localStorage.setItem(KEY, theme)
    document.documentElement.dataset.theme = theme
  } else {
    localStorage.removeItem(KEY)
    delete document.documentElement.dataset.theme
  }
}
