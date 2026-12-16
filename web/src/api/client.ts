import { t } from '../i18n'

export class ApiError extends Error {
  readonly status: number

  /** Código estable del error, para traducirlo. */
  readonly code?: string
  readonly params?: Record<string, string | number>

  constructor(status: number, message: string, code?: string, params?: Record<string, string | number>) {
    super(message)
    this.code = code
    this.params = params
    this.name = 'ApiError'
    this.status = status
  }
}

type Init = { method?: string; body?: unknown }

/**
 * Llama a la API de Custos (mismo origen, con la cookie de sesión).
 * Si la respuesta no es 2xx lanza ApiError con el mensaje y el código que manda el servidor.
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
    throw new ApiError(0, t('errors.network'))
  }

  if (res.status === 204) return undefined as T

  let data: unknown = null
  try {
    data = await res.json()
  } catch {
    // la respuesta no trae JSON (p. ej. un 502 de un proxy)
  }

  if (!res.ok) {
    const body = data as { error?: unknown; code?: string; params?: Record<string, string | number> } | null
    if (typeof body?.error !== 'string') throw new ApiError(res.status, t('errors.network'))
    throw new ApiError(res.status, body.error, body.code, body.params)
  }
  return data as T
}
