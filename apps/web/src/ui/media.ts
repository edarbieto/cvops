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

/** Narrow windows and phones (styles/phone.css): secondary actions move into menus. */
export const COMPACT = '(max-width: 900px)'
