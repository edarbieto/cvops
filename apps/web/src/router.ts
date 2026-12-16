import { useEffect, useState } from 'react'

/** Where the signed-in app lives; the public pages (landing, About, legal) sit outside it. */
export const APP = '/app'

/** The address of an app page: app('/cvs/1') → '/app/cvs/1', app('/') → '/app'. */
export const app = (path: string) => (path === '/' ? APP : APP + path)

/** The app's own path of an address: '/app/cvs/1' → '/cvs/1', '/app' → '/'. */
const inApp = (pathname: string) => (pathname.startsWith(APP) ? pathname.slice(APP.length) || '/' : pathname)

/** Client-side navigation between app pages, without a full page load. Paths are the app's own. */
export function navigate(path: string) {
  window.history.pushState(null, '', app(path))
  window.dispatchEvent(new PopStateEvent('popstate'))
}

/** The current app page, as the app's own path ('/', '/cvs/…', '/account'…). */
export function usePath(): string {
  const [path, setPath] = useState(inApp(window.location.pathname))
  useEffect(() => {
    const onChange = () => setPath(inApp(window.location.pathname))
    window.addEventListener('popstate', onChange)
    return () => window.removeEventListener('popstate', onChange)
  }, [])
  return path
}
