import { lazy, Suspense, useState } from 'react'
import { logout, type Me } from './api'
import CvList from './CvList'
import { usePath } from './router'

// The editor pulls in CodeMirror and typst.ts; load it only when a CV is opened.
const CvPage = lazy(() => import('./CvPage'))

export default function Shell({ me }: { me: Me }) {
  const [busy, setBusy] = useState(false)
  const path = usePath()
  const cvMatch = path.match(/^\/cvs\/([0-9a-f-]{36})$/)

  async function onLogout() {
    setBusy(true)
    try {
      await logout()
    } finally {
      window.location.assign('/login')
    }
  }

  return (
    <>
      <header className="topbar">
        <strong>CVOps</strong>
        <div className="user">
          {me.avatar_url && <img src={me.avatar_url} alt="" width={28} height={28} />}
          <span>{me.display_name || me.email}</span>
          <button type="button" onClick={onLogout} disabled={busy}>
            Sign out
          </button>
        </div>
      </header>
      <main className="app">
        {cvMatch ? (
          <Suspense fallback={null}>
            <CvPage key={cvMatch[1]} id={cvMatch[1]} />
          </Suspense>
        ) : (
          <CvList />
        )}
      </main>
    </>
  )
}
