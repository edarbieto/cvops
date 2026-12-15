import { DownloadSimple, Trash, User } from '@phosphor-icons/react'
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
      <div className="page-head">
        <h1>Account</h1>
      </div>

      <section className="panel profile">
        <span className="avatar" aria-hidden="true">
          {me.avatar_url ? <img src={me.avatar_url} alt="" width={40} height={40} /> : <User size={20} />}
        </span>
        <div>
          <div className="row-title">{me.display_name || me.email}</div>
          {me.display_name && <div className="row-meta">{me.email}</div>}
        </div>
        <span className="spacer" />
        {me.identities.map((i) => (
          <span key={i.provider} className="tag" title={`Signed in with ${i.provider}`}>
            {i.provider}
          </span>
        ))}
      </section>

      <section className="panel">
        <div className="panel-head">
          <h2>Your data</h2>
        </div>
        <p className="muted">
          Download everything this account holds: every CV with its draft, versions and translations as rendercv
          YAML, plus your applications and share links as JSON.
        </p>
        <div>
          <a className="button" href={ACCOUNT_EXPORT_URL} download>
            <DownloadSimple size={16} />
            Download my data
            <span className="tag">zip</span>
          </a>
        </div>
      </section>

      <section className="panel danger-zone">
        <div className="panel-head">
          <h2>Delete account</h2>
        </div>
        <p className="muted">
          This deletes your account and everything in it: CVs, versions, translations, applications and share links
          (they stop working). It cannot be undone, so download your data first.
        </p>
        <form onSubmit={onDelete}>
          <label className="field grow">
            <span>
              Type <code>{me.email}</code> to confirm
            </span>
            <input value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" spellCheck={false} />
          </label>
          <button type="submit" className="danger" disabled={busy || !matches}>
            <Trash size={16} />
            Delete my account
          </button>
        </form>
        {error && <p className="alert danger">{error}</p>}
      </section>
    </div>
  )
}
