import type { ReactNode } from 'react'

export type TabItem<T extends string> = { id: T; label: ReactNode }

/** Attributes of the panel a tab of `Tabs` (same `idBase`) shows. */
export function tabPanel(idBase: string, id: string) {
  return { role: 'tabpanel', id: `${idBase}-panel-${id}`, 'aria-labelledby': `${idBase}-tab-${id}` } as const
}
