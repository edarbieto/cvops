import { useLayoutEffect, useRef, type ReactNode } from 'react'
import { updateMe, type Me } from '../api'
import { PrefsContext, type Prefs } from './prefs'

type Props = { me: Me; onMeChange: (me: Me) => void; children: ReactNode }

/** Provides usePrefs: preferences are shown at once and put back if saving fails. */
export function PrefsProvider({ me, onMeChange, children }: Props) {
  // Several changes can be in flight: each builds on the latest account, not on a stale render.
  const latest = useRef(me)
  useLayoutEffect(() => {
    latest.current = me
  }, [me])

  async function setPrefs(patch: Partial<Prefs>) {
    const before = latest.current
    latest.current = { ...before, ...patch }
    onMeChange(latest.current)
    try {
      await updateMe(patch)
    } catch (err) {
      const keys = Object.keys(patch) as (keyof Prefs)[]
      latest.current = { ...latest.current, ...Object.fromEntries(keys.map((k) => [k, before[k]])) }
      onMeChange(latest.current)
      throw err
    }
  }

  return <PrefsContext.Provider value={{ prefs: me, setPrefs }}>{children}</PrefsContext.Provider>
}
