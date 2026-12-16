import { GithubLogo, GoogleLogo, SignIn } from '@phosphor-icons/react'

/** The mark of a sign-in provider. */
export default function ProviderIcon({ provider, size = 16 }: { provider: string; size?: number }) {
  if (provider === 'google') return <GoogleLogo size={size} />
  if (provider === 'github') return <GithubLogo size={size} />
  return <SignIn size={size} />
}
