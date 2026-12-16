import { useEffect, useRef } from 'react'
import { useLocation } from 'react-router-dom'

/**
 * Recarga el panel cuando el servidor sirve una versión nueva: el script de entrada de Vite lleva un
 * hash, así que basta con ver si el index.html actual sigue nombrando el que está cargado.
 */
export function useReloadOnUpdate() {
  const { pathname } = useLocation()
  const stale = useRef(false)

  useEffect(() => {
    if (stale.current) window.location.reload()
  }, [pathname])

  useEffect(() => {
    const src = document.querySelector('script[type="module"][src]')?.getAttribute('src')
    if (!src) return

    async function check() {
      try {
        const res = await fetch('/', { cache: 'no-store' })
        if (!res.ok || (await res.text()).includes(`"${src}"`)) return
      } catch {
        return // el servidor puede estar reiniciándose
      }
      stale.current = true
      // A la vista, o con un formulario a medias, se espera a que el usuario cambie de sección.
      if (document.visibilityState === 'hidden' && !document.querySelector('form')) window.location.reload()
    }

    const timer = setInterval(check, 60_000)
    document.addEventListener('visibilitychange', check)
    return () => {
      clearInterval(timer)
      document.removeEventListener('visibilitychange', check)
    }
  }, [])
}
