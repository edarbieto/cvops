import { Code, ListBullets } from '@phosphor-icons/react'
import type { Messages } from '../i18n/en'
import type { TabItem } from '../ui/tabPanel'

/** The two views of a CV's text, shared by the CV page and the translation page. */
export const editorTabs = (t: Messages): TabItem<'yaml' | 'form'>[] => [
  {
    id: 'yaml',
    label: (
      <>
        <Code size={16} />
        {t.editor.tabYaml}
      </>
    ),
  },
  {
    id: 'form',
    label: (
      <>
        <ListBullets size={16} />
        {t.editor.tabForm}
      </>
    ),
  },
]
