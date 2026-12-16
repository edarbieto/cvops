/**
 * iOS zooms into any field (the YAML editor included) whose text is under 16 px, and stays
 * zoomed. `maximum-scale=1` stops that; iOS still lets people pinch to zoom, so it is added
 * there only: Android would honour it and block pinch zoom.
 */
export function preventIosFocusZoom() {
  const ios = /iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.userAgent.includes('Macintosh') && navigator.maxTouchPoints > 1)
  const meta = document.querySelector<HTMLMetaElement>('meta[name="viewport"]')
  if (ios && meta && !meta.content.includes('maximum-scale')) meta.content += ', maximum-scale=1'
}
