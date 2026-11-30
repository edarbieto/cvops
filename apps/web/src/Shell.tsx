import { useState } from 'react'
import { logout, type Me } from './api'

export default function Shell({ me }: { me: Me }) {
  const [busy, setBusy] = useState(false)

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
        <h1>Your CVs</h1>
        <p className="muted">No CVs yet.</p>
      </main>
    </>
  )
}
