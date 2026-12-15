import { Code, ListBullets } from '@phosphor-icons/react'
import type { TabItem } from '../ui/tabPanel'

/** The two views of a CV's text, shared by the CV page and the translation page. */
export const EDITOR_TABS: TabItem<'yaml' | 'form'>[] = [
  {
    id: 'yaml',
    label: (
      <>
        <Code size={16} />
        YAML
      </>
    ),
  },
  {
    id: 'form',
    label: (
      <>
        <ListBullets size={16} />
        Form
      </>
    ),
  },
]
