import { useCallback, useEffect, useMemo, useState, type ReactNode } from 'react'
import type { Messages } from './en.ts'
import { I18nContext, loadMessages, rememberLang, type Lang } from './i18n.ts'

/** Holds the interface language; switching loads its catalogue first, then swaps. */
export function I18nProvider({ initial, children }: { initial: { lang: Lang; t: Messages }; children: ReactNode }) {
  const [state, setState] = useState(initial)

  const setLang = useCallback(async (lang: Lang) => {
    const t = await loadMessages(lang)
    setState((cur) => (cur.lang === lang ? cur : { lang, t }))
  }, [])

  useEffect(() => {
    document.documentElement.lang = state.lang === 'xx' ? 'en' : state.lang
    rememberLang(state.lang)
  }, [state.lang])

  const value = useMemo(() => ({ ...state, setLang }), [state, setLang])
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}
