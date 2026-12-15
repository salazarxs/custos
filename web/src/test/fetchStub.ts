import { vi } from 'vitest'

type Handler = unknown | ((body: unknown) => unknown)
type Routes = Record<string, Handler | { status: number; body?: unknown }>

export type Call = { method: string; path: string; body: unknown }

/**
 * Sustituye fetch por un enrutador de pruebas. Las claves son "MÉTODO /ruta"; el valor es el JSON que se
 * responde, una función que lo calcula a partir del cuerpo, o { status, body } para forzar un error.
 * Una ruta sin definir responde 404 y queda registrada, para que un test que olvide una la delate.
 */
export function stubApi(routes: Routes): { calls: Call[] } {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      const path = String(input)
      const body = typeof init?.body === 'string' ? JSON.parse(init.body) : undefined
      calls.push({ method, path, body })

      const route = routes[`${method} ${path}`]
      if (route === undefined) {
        return new Response(JSON.stringify({ error: 'No encontrado' }), { status: 404 })
      }
      if (route && typeof route === 'object' && typeof (route as { status?: unknown }).status === 'number') {
        const r = route as { status: number; body?: unknown }
        return new Response(r.status === 204 ? null : JSON.stringify(r.body ?? null), { status: r.status })
      }
      const value = typeof route === 'function' ? (route as (b: unknown) => unknown)(body) : route
      return new Response(JSON.stringify(value), { status: 200, headers: { 'Content-Type': 'application/json' } })
    }),
  )
  return { calls }
}
