import { useState, type FormEvent } from 'react'
import { ACCOUNT_EXPORT_URL, ApiError, deleteAccount, type Me } from './api'

export default function AccountPage({ me }: { me: Me }) {
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const matches = confirm.trim().toLowerCase() === me.email.toLowerCase()

  async function onDelete(e: FormEvent) {
    e.preventDefault()
    if (!matches) return
    setBusy(true)
    setError(null)
    try {
      await deleteAccount(confirm)
      window.location.assign('/login')
    } catch (err) {
      setError(err instanceof ApiError && err.code === 'CONFIRMATION_INVALID' ? 'That is not your email.' : (err as Error).message)
      setBusy(false)
    }
  }

  return (
    <div className="account">
      <h1>Account</h1>
      <p>
        {me.display_name && <strong>{me.display_name} · </strong>}
        {me.email}
        <br />
        <span className="muted">Signed in with {me.identities.map((i) => i.provider).join(', ')}</span>
      </p>

      <section>
        <h2>Your data</h2>
        <p>
          Download everything this account holds: every CV with its draft, versions and translations as rendercv
          YAML, plus your applications and share links as JSON.
        </p>
        <a className="button" href={ACCOUNT_EXPORT_URL} download>
          Download my data (ZIP)
        </a>
      </section>

      <section className="danger-zone">
        <h2>Delete account</h2>
        <p>
          This deletes your account and everything in it: CVs, versions, translations, applications and share links
          (they stop working). It cannot be undone, so download your data first.
        </p>
        <form onSubmit={onDelete}>
          <label>
            Type <strong>{me.email}</strong> to confirm
            <input value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" spellCheck={false} />
          </label>
          <button type="submit" className="danger" disabled={busy || !matches}>
            Delete my account
          </button>
        </form>
        {error && <p className="alert danger">{error}</p>}
      </section>
    </div>
  )
}
