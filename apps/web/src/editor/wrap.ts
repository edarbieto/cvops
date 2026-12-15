import { useState } from 'react'

const KEY = 'cvops-yaml-wrap'

/** Word wrap in the YAML editor, remembered across pages and visits. */
export function useWrap(): [boolean, () => void] {
  const [wrap, setWrap] = useState(() => localStorage.getItem(KEY) === 'on')
  const toggle = () =>
    setWrap((w) => {
      localStorage.setItem(KEY, w ? 'off' : 'on')
      return !w
    })
  return [wrap, toggle]
}
