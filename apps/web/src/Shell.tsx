import { useState } from 'react'
import { logout, type Me } from './api'
import CvList from './CvList'
import CvPage from './CvPage'
import { usePath } from './router'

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
        {cvMatch ? <CvPage key={cvMatch[1]} id={cvMatch[1]} /> : <CvList />}
      </main>
    </>
  )
}
