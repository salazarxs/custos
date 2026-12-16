import { useLayoutEffect, useRef, type UIEvent } from 'react'
import { locale } from '../../i18n'

// El mismo tope que el servidor.
export const MAX_SOURCES = 64

export const time = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })

/** La vista sigue al final mientras no se suba a mirar líneas anteriores. */
export function useStickToEnd() {
  const panel = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const toEnd = () => {
    stick.current = true
    if (panel.current) panel.current.scrollTop = panel.current.scrollHeight
  }
  useLayoutEffect(() => {
    if (stick.current) toEnd()
  })
  const onScroll = (e: UIEvent<HTMLElement>) => {
    const el = e.currentTarget
    stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
  }
  return { panel, toEnd, onScroll }
}
