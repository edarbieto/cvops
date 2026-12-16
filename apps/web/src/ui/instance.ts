import { useEffect, useState } from 'react'
import { getInstance, type Instance } from '../api'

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
