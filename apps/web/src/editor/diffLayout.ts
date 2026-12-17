import { errorText, useT } from '../i18n/i18n'
import { usePrefs } from '../ui/prefs'
import { useToast } from '../ui/toasts'

/** How diffs are shown: an account preference, so the same on every device. Phones always
 * show one column, whatever it says. */
export function useDiffView(): ['split' | 'unified', () => void] {
  const { prefs, setPrefs } = usePrefs()
  const t = useT()
  const toast = useToast()
  const toggle = () => {
    setPrefs({ diff_view: prefs.diff_view === 'split' ? 'unified' : 'split' }).catch((err) =>
      toast({ kind: 'error', title: errorText(t, err) }),
    )
  }
  return [prefs.diff_view, toggle]
}
