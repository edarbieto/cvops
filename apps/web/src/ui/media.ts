import { useSyncExternalStore } from 'react'

/** Whether a CSS media query matches, following changes (a rotated phone, a resized window). */
export function useMedia(query: string): boolean {
  return useSyncExternalStore(
    (onChange) => {
      const list = matchMedia(query)
      list.addEventListener('change', onChange)
      return () => list.removeEventListener('change', onChange)
    },
    () => matchMedia(query).matches,
  )
}

/** The phone layout's breakpoint (styles/phone.css). */
export const PHONE = '(max-width: 640px)'
