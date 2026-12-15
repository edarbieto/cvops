import { useLayoutEffect, useRef, type TextareaHTMLAttributes } from 'react'

/**
 * A textarea that grows with its text, keeping one empty line below the last one as a hint
 * that more can follow. It re-measures when its width changes, since that changes the wrapping.
 */
export default function AutoTextarea(props: TextareaHTMLAttributes<HTMLTextAreaElement>) {
  const ref = useRef<HTMLTextAreaElement>(null)

  useLayoutEffect(() => {
    const el = ref.current
    if (!el) return
    const fit = () => {
      const style = getComputedStyle(el)
      const line = parseFloat(style.lineHeight) || 20
      const borders = parseFloat(style.borderTopWidth) + parseFloat(style.borderBottomWidth)
      el.style.height = 'auto'
      el.style.height = `${el.scrollHeight + borders + line}px`
    }
    fit()
    let width = el.offsetWidth
    const observer = new ResizeObserver(() => {
      if (el.offsetWidth === width) return
      width = el.offsetWidth
      fit()
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [props.value])

  return <textarea ref={ref} rows={1} {...props} />
}
