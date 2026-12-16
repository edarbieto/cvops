import { useT } from '../i18n/i18n'
import { useInstance } from '../ui/instance'

/** Footer of the pages outside the app: license, About and the source code (AGPL-3.0 §13). */
export default function SiteFooter() {
  const t = useT()
  const source = useInstance()?.source_url
  return (
    <footer className="site-foot small muted">
      <span>CVOps · {t.site.footerLicense}</span>
      <a href="/about">{t.site.about}</a>
      <a href="/privacy">{t.legal.privacyLink}</a>
      <a href="/terms">{t.legal.termsLink}</a>
      {source && (
        <a href={source} target="_blank" rel="noopener noreferrer">
          {t.site.sourceCode}
        </a>
      )}
      <a href="https://github.com/rendercv/rendercv" target="_blank" rel="noopener noreferrer">
        {t.site.builtOn}
      </a>
    </footer>
  )
}
