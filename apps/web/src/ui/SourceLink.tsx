import { Code, GithubLogo } from '@phosphor-icons/react'
import { useT } from '../i18n/i18n'
import { useInstance } from './instance'

/** Link to this instance's source code (AGPL-3.0 §13), shown on every page. */
export default function SourceLink({ className = 'button ghost icon' }: { className?: string }) {
  const t = useT()
  const url = useInstance()?.source_url
  if (!url) return null
  const github = new URL(url).hostname === 'github.com'
  return (
    <a className={className} href={url} target="_blank" rel="noopener noreferrer" aria-label={t.site.sourceCode} title={t.site.sourceCode}>
      {github ? <GithubLogo size={16} /> : <Code size={16} />}
    </a>
  )
}
