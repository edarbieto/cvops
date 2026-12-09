/** The languages a CV can be written or translated in (same list as the API's). */
export const LANGUAGES: Record<string, string> = {
  en: 'English',
  es: 'Spanish',
  de: 'German',
  fr: 'French',
  pt: 'Portuguese',
  it: 'Italian',
}

export const languageName = (locale: string) => LANGUAGES[locale] ?? locale
