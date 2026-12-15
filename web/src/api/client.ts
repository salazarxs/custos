export class ApiError extends Error {
  readonly status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

const NETWORK_ERROR = 'No se pudo conectar con Custos'

type Init = { method?: string; body?: unknown }

/**
 * Llama a la API de Custos (mismo origen, con la cookie de sesión).
 * Si la respuesta no es 2xx lanza ApiError con el mensaje en español que manda el servidor.
 */
export async function api<T>(path: string, init: Init = {}): Promise<T> {
  const hasBody = init.body !== undefined

  let res: Response
  try {
    res = await fetch(path, {
      method: init.method ?? 'GET',
      credentials: 'same-origin',
      headers: hasBody ? { 'Content-Type': 'application/json' } : undefined,
      body: hasBody ? JSON.stringify(init.body) : undefined,
    })
  } catch {
    throw new ApiError(0, NETWORK_ERROR)
  }

  if (res.status === 204) return undefined as T

  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    // la respuesta no trae JSON (p. ej. un 502 de un proxy)
  }

  if (!res.ok) {
    const message = (data as { error?: unknown } | null)?.error
    throw new ApiError(res.status, typeof message === 'string' ? message : NETWORK_ERROR)
  }
  return data as T
}
