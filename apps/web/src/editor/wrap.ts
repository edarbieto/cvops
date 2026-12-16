import { errorText, useT } from '../i18n/i18n'
import { usePrefs } from '../ui/prefs'
import { useToast } from '../ui/toasts'

/** Word wrap in the YAML editor: an account preference, so the same on every device. */
export function useWrap(): [boolean, () => void] {
  const { prefs, setPrefs } = usePrefs()
  const t = useT()
  const toast = useToast()
  const toggle = () => {
    setPrefs({ yaml_wrap: !prefs.yaml_wrap }).catch((err) => toast({ kind: 'error', title: errorText(t, err) }))
  }
  return [prefs.yaml_wrap, toggle]
}
