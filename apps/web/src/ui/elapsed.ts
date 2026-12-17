import { useEffect, useState } from 'react'

/** After this many seconds a wait is called slow, and the page says it may take longer. */
export const SLOW_SECONDS = 15

/** Whole seconds since `active` became true; 0 while it is false. */
export function useElapsed(active: boolean): number {
  const [since, setSince] = useState<number | null>(null)
  const [now, setNow] = useState(0)
  useEffect(() => {
    if (!active) return
    const start = Date.now()
    const tick = () => {
      setSince(start)
      setNow(Date.now())
    }
    const first = window.setTimeout(tick, 0)
    const timer = window.setInterval(tick, 1000)
    return () => {
      window.clearTimeout(first)
      window.clearInterval(timer)
      setSince(null)
    }
  }, [active])
  return active && since !== null ? Math.floor((now - since) / 1000) : 0
}
