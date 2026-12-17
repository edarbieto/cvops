import { DownloadSimple, Trash, User } from '@phosphor-icons/react'
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { ACCOUNT_EXPORT_URL, deleteAccount, linkUrl, unlinkIdentity, updateMe, type Me } from './api'
import { errorText, loadMessages, UI_LANG_NAMES, UI_LANGS, useI18n, userLang } from './i18n/i18n'
import { useDialog } from './ui/dialogs'
import { providerName, useInstance } from './ui/instance'
import { usePrefs, type Prefs } from './ui/prefs'
import ProviderIcon from './ui/ProviderIcon'
import { app } from './router'
import { useToast } from './ui/toasts'

export default function AccountPage({ me, onMeChange }: { me: Me; onMeChange: (me: Me) => void }) {
  const { t, setLang } = useI18n()
  const toast = useToast()
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // The account's choice; '' follows the browser.
  const [uiLocale, setUiLocale] = useState(me.ui_locale ?? '')
  const matches = confirm.trim().toLowerCase() === me.email.toLowerCase()
  const { prefs, setPrefs } = usePrefs()
  const dialog = useDialog()
  const instance = useInstance()
  const [unlinking, setUnlinking] = useState<string | null>(null)
  // Providers this instance offers, plus any connected one it no longer offers.
  const providers = [...new Set([...(instance?.providers ?? []), ...me.identities.map((i) => i.provider)])]

  // Back from connecting a provider: /account?linked=<provider> or ?link_error=<code>.
  const reported = useRef(false)
  useEffect(() => {
    if (reported.current) return
    reported.current = true
    const params = new URLSearchParams(window.location.search)
    const linked = params.get('linked')
    const failed = params.get('link_error')
    if (!linked && !failed) return
    window.history.replaceState(null, '', app('/account'))
    if (linked) toast({ title: t.account.linked(providerName(linked)) })
    else {
      const errors = t.account.linkErrors
      toast({ kind: 'error', title: errors[failed as keyof typeof errors] ?? errors.link_failed })
    }
  }, [t, toast])

  async function onUnlink(provider: string) {
    const name = providerName(provider)
    const ok = await dialog.confirm({
      title: t.account.disconnectTitle(name),
      body: t.account.disconnectBody(name),
      confirmLabel: t.account.disconnect,
      danger: true,
    })
    if (!ok) return
    setUnlinking(provider)
    try {
      onMeChange(await unlinkIdentity(provider))
      toast({ title: t.account.unlinked(name) })
    } catch (err) {
      toast({ kind: 'error', title: errorText(t, err) })
    } finally {
      setUnlinking(null)
    }
  }

  async function onPrefs(patch: Partial<Prefs>) {
    try {
      await setPrefs(patch)
      toast({ title: t.account.preferencesSaved })
    } catch (err) {
      toast({ kind: 'error', title: errorText(t, err) })
    }
  }

  async function onLanguage(value: string) {
    const previous = uiLocale
    setUiLocale(value)
    try {
      const updated = await updateMe({ ui_locale: value || null })
      onMeChange(updated)
      const lang = userLang(updated.ui_locale)
      const next = await loadMessages(lang)
      await setLang(lang)
      toast({ title: next.account.languageSaved })
    } catch (err) {
      setUiLocale(previous)
      toast({ kind: 'error', title: errorText(t, err) })
    }
  }

  async function onDelete(e: FormEvent) {
    e.preventDefault()
    if (!matches) return
    setBusy(true)
    setError(null)
    try {
      await deleteAccount(confirm)
      window.location.assign('/login')
    } catch (err) {
      setError(errorText(t, err))
      setBusy(false)
    }
  }

  const [before, email, after] = t.account.typeToConfirm(me.email)
  return (
    <div className="account">
      <div className="page-head">
        <h1>{t.account.heading}</h1>
      </div>

      <section className="panel profile">
        <span className="avatar" aria-hidden="true">
          {me.avatar_url ? <img src={me.avatar_url} alt="" width={40} height={40} /> : <User size={20} />}
        </span>
        <div>
          <div className="row-title">{me.display_name || me.email}</div>
          {me.display_name && <div className="row-meta">{me.email}</div>}
        </div>
      </section>

      <section className="panel">
        <div className="panel-head">
          <h2>{t.account.signInHeading}</h2>
        </div>
        <p className="muted">{t.account.signInHint}</p>
        <ul className="sign-ins">
          {providers.map((p) => {
            const identity = me.identities.find((i) => i.provider === p)
            return (
              <li key={p}>
                <ProviderIcon provider={p} size={20} />
                <div>
                  <div className="row-title">{providerName(p)}</div>
                  <div className="row-meta">{identity ? identity.email : t.account.notConnected}</div>
                </div>
                <span className="spacer" />
                {!identity ? (
                  <a className="button sm" href={linkUrl(p)}>
                    {t.account.connect}
                  </a>
                ) : (
                  me.identities.length > 1 && (
                    <button type="button" className="sm" disabled={unlinking !== null} onClick={() => void onUnlink(p)}>
                      {t.account.disconnect}
                    </button>
                  )
                )}
              </li>
            )
          })}
        </ul>
        {me.identities.length === 1 && providers.length > 1 && <p className="muted small">{t.account.onlyMethod}</p>}
      </section>

      <section className="panel">
        <div className="panel-head">
          <h2>{t.account.languageHeading}</h2>
        </div>
        <p className="muted">{t.account.languageHint}</p>
        <label className="field language-pick">
          <span className="sr-only">{t.account.languageHeading}</span>
          <select value={uiLocale} onChange={(e) => void onLanguage(e.target.value)}>
            <option value="">{t.account.languageAuto}</option>
            {UI_LANGS.map((l) => (
              <option key={l} value={l} lang={l}>
                {UI_LANG_NAMES[l]}
              </option>
            ))}
          </select>
        </label>
      </section>

      <section className="panel">
        <div className="panel-head">
          <h2>{t.account.editorHeading}</h2>
        </div>
        <p className="muted">{t.account.editorHint}</p>
        <label className="field editor-pick">
          <span>{t.account.openIn}</span>
          <select
            value={prefs.editor_view}
            onChange={(e) => void onPrefs({ editor_view: e.target.value as Prefs['editor_view'] })}
          >
            <option value="yaml">{t.editor.tabYaml}</option>
            <option value="form">{t.editor.tabForm}</option>
          </select>
        </label>
        <label className="check">
          <input
            type="checkbox"
            checked={prefs.yaml_wrap}
            onChange={(e) => void onPrefs({ yaml_wrap: e.target.checked })}
          />
          {t.account.wrapLines}
        </label>
        <label className="field editor-pick">
          <span>{t.account.diffView}</span>
          <select
            value={prefs.diff_view}
            onChange={(e) => void onPrefs({ diff_view: e.target.value as Prefs['diff_view'] })}
          >
            <option value="split">{t.account.diffSplit}</option>
            <option value="unified">{t.account.diffUnified}</option>
          </select>
        </label>
      </section>

      <section className="panel">
        <div className="panel-head">
          <h2>{t.account.dataHeading}</h2>
        </div>
        <p className="muted">{t.account.dataBody}</p>
        <div>
          <a className="button" href={ACCOUNT_EXPORT_URL} download>
            <DownloadSimple size={16} />
            {t.account.download}
            <span className="tag">zip</span>
          </a>
        </div>
      </section>

      <section className="panel danger-zone">
        <div className="panel-head">
          <h2>{t.account.deleteHeading}</h2>
        </div>
        <p className="muted">{t.account.deleteBody}</p>
        <form onSubmit={onDelete}>
          <label className="field grow">
            <span>
              {before}
              <code>{email}</code>
              {after}
            </span>
            <input value={confirm} onChange={(e) => setConfirm(e.target.value)} autoComplete="off" spellCheck={false} />
          </label>
          <button type="submit" className="danger" disabled={busy || !matches}>
            <Trash size={16} />
            {t.account.deleteConfirm}
          </button>
        </form>
        {error && <p className="alert danger">{error}</p>}
      </section>
    </div>
  )
}
