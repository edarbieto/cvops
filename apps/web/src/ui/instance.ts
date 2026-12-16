import { useEffect, useState } from 'react'
import { getInstance, type Instance } from '../api'

const PROVIDER_NAMES: Record<string, string> = { google: 'Google', github: 'GitHub' }

/** How a sign-in provider is named in the interface. */
export const providerName = (provider: string) => PROVIDER_NAMES[provider] ?? provider

/** The instance's public settings, or null until they arrive (or if they cannot). */
export function useInstance(): Instance | null {
  const [instance, setInstance] = useState<Instance | null>(null)
  useEffect(() => {
    let live = true
    getInstance().then(
      (i) => live && setInstance(i),
      () => {},
    )
    return () => {
      live = false
    }
  }, [])
  return instance
}
