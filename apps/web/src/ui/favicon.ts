/**
 * The tab icon follows the browser's color scheme, not the app theme: it sits on the
 * browser's tab bar. Black square on light browsers, white square on dark ones. PNG, so
 * every browser (Safari included) shows the same icon.
 */
export function followBrowserScheme() {
  const link = document.querySelector<HTMLLinkElement>('link[rel="icon"]')
  if (!link) return
  const dark = window.matchMedia('(prefers-color-scheme: dark)')
  const apply = () => {
    link.href = dark.matches ? '/favicon-dark.png' : '/favicon-light.png'
  }
  apply()
  dark.addEventListener('change', apply)
}
