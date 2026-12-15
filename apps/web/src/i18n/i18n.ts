import { createContext, useContext } from 'react'
import { ApiError } from '../api'
import en, { type Messages } from './en.ts'

/**
 * Interface language (ADR-012): catalogues, the current one in context, and how a
 * language is picked. `xx` is a dev-only pseudo-language that wraps every message in
 * ⟦…⟧, so text still written inline stands out.
 */
export const UI_LANGS = ['en', 'es'] as const
export type UiLang = (typeof UI_LANGS)[number]
export type Lang = UiLang | 'xx'

/** Native names, for the picker: each reads in its own language. */
export const UI_LANG_NAMES: Record<UiLang, string> = { en: 'English', es: 'Español' }

const STORAGE_KEY = 'cvops.lang'

const isUiLang = (v: unknown): v is UiLang => UI_LANGS.includes(v as UiLang)

/** The first browser language the interface has, else English. */
export function browserLang(): UiLang {
  for (const tag of navigator.languages ?? [navigator.language]) {
    const base = tag.toLowerCase().split('-')[0]
    if (isUiLang(base)) return base
  }
  return 'en'
}

/** The language to start with before /me answers: the last one used, or the browser's. */
export function initialLang(): Lang {
  if (import.meta.env.DEV && new URLSearchParams(window.location.search).get('lang') === 'xx') return 'xx'
  const stored = localStorage.getItem(STORAGE_KEY)
  return isUiLang(stored) ? stored : browserLang()
}

export function rememberLang(lang: Lang) {
  if (lang !== 'xx') localStorage.setItem(STORAGE_KEY, lang)
}

/** A user's language: their choice on the account page, else the browser's. */
export const userLang = (choice: string | null | undefined): UiLang => (isUiLang(choice) ? choice : browserLang())

export async function loadMessages(lang: Lang): Promise<Messages> {
  if (lang === 'es') return (await import('./es.ts')).default
  if (lang === 'xx' && import.meta.env.DEV) return (await import('./pseudo.ts')).default
  return en
}

export type I18n = { lang: Lang; t: Messages; setLang: (lang: Lang) => Promise<void> }

export const I18nContext = createContext<I18n>({ lang: 'en', t: en, setLang: async () => {} })

export const useI18n = () => useContext(I18nContext)
export const useT = () => useContext(I18nContext).t

/** A message for an error: the API code in the catalogue, else the code itself. */
export function errorText(t: Messages, err: unknown): string {
  if (err instanceof ApiError) return t.errors[err.code] ?? t.common.unknownError(err.code)
  if (err instanceof TypeError) return t.common.networkError // fetch could not reach the server
  return err instanceof Error ? err.message : String(err)
}
