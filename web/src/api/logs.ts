import { useEffect, useState } from 'react'
import { detectLevel, type Level } from '../lib/logLevel'

export type LogLine = { id: number; c: string; t: number; msg: string; level: Level }

// shortcut: tope de líneas en memoria y en el DOM, sin virtualizar; virtualizar si se quiere más historial.
export const MAX_LINES = 5000
const FLUSH_MS = 200
const RETRY_MS = 3000
// eslint-disable-next-line no-control-regex
const ANSI = /\x1b\[[0-9;?]*[A-Za-z]/g

let nextId = 0

/**
 * Logs en vivo de varios contenedores por una sola conexión SSE (el navegador limita las conexiones
 * por origen). Al cambiar la selección se abre de nuevo. Las líneas quedan ordenadas por hora.
 */
export function useLogStream(containers: string[]) {
  const query = [...containers].sort().map((c) => `c=${encodeURIComponent(c)}`).join('&')
  const [lines, setLines] = useState<LogLine[]>([])
  const [warnings, setWarnings] = useState<Record<string, string>>({})
  const [broken, setBroken] = useState(false)
  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    if (!query) return
    const source = new EventSource(`/api/logs/stream?${query}`)
    let pending: LogLine[] = []
    let first = true
    let retry: ReturnType<typeof setTimeout> | undefined

    source.onopen = () => {
      setBroken(false)
      // Una conexión nueva trae otra vez las últimas líneas; una reconexión del navegador, solo lo que falta.
      if (first) {
        first = false
        setLines([])
        setWarnings({})
      }
    }
    source.onmessage = (e: MessageEvent<string>) => {
      const { c, t, msg } = JSON.parse(e.data) as { c: string; t: number; msg: string }
      const clean = msg.replace(ANSI, '')
      pending.push({ id: nextId++, c, t, msg: clean, level: detectLevel(clean) })
    }
    source.addEventListener('aviso', (e) => {
      const { c, msg } = JSON.parse((e as MessageEvent<string>).data) as { c: string; msg: string }
      setWarnings((w) => ({ ...w, [c]: msg }))
    })
    source.onerror = () => {
      setBroken(true)
      // Ante una respuesta que no es 200, el navegador se rinde: se reintenta a mano.
      if (source.readyState === EventSource.CLOSED) retry = setTimeout(() => setAttempt((a) => a + 1), RETRY_MS)
    }

    // Se agrupa para no repintar una vez por línea en las ráfagas.
    const flush = setInterval(() => {
      if (pending.length === 0) return
      const batch = pending
      pending = []
      setLines((prev) => prev.concat(batch).sort((a, b) => a.t - b.t).slice(-MAX_LINES))
    }, FLUSH_MS)

    return () => {
      source.close()
      clearInterval(flush)
      clearTimeout(retry)
    }
  }, [query, attempt])

  return { lines, warnings, broken: broken && query !== '' }
}
