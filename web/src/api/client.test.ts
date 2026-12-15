import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from './client'

function stubFetch(response: Response | Error) {
  const fn = vi.fn(async (_url: string, _init?: RequestInit) => {
    if (response instanceof Error) throw response
    return response
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('api', () => {
  it('devuelve el JSON de una respuesta correcta', async () => {
    stubFetch(new Response(JSON.stringify({ hostname: 'home-server' }), { status: 200 }))
    await expect(api<{ hostname: string }>('/api/host')).resolves.toEqual({ hostname: 'home-server' })
  })

  it('envía el cuerpo como JSON con la cookie del mismo origen', async () => {
    const fetchFn = stubFetch(new Response('{}', { status: 200 }))
    await api('/api/auth/login', { method: 'POST', body: { username: 'admin', password: 'x' } })

    const [url, init] = fetchFn.mock.calls[0]
    expect(url).toBe('/api/auth/login')
    expect(init?.method).toBe('POST')
    expect(init?.credentials).toBe('same-origin')
    expect(init?.body).toBe('{"username":"admin","password":"x"}')
    expect(new Headers(init?.headers).get('Content-Type')).toBe('application/json')
  })

  it('devuelve undefined en un 204', async () => {
    stubFetch(new Response(null, { status: 204 }))
    await expect(api('/api/auth/logout', { method: 'POST' })).resolves.toBeUndefined()
  })

  it('lanza ApiError con el mensaje del servidor', async () => {
    stubFetch(new Response(JSON.stringify({ error: 'Usuario o contraseña incorrectos' }), { status: 401 }))

    const err = await api('/api/auth/login').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect((err as ApiError).status).toBe(401)
    expect((err as ApiError).message).toBe('Usuario o contraseña incorrectos')
  })

  it('usa un mensaje genérico si el error no trae JSON', async () => {
    stubFetch(new Response('<html>Bad Gateway</html>', { status: 502 }))

    const err = (await api('/api/host').catch((e: unknown) => e)) as ApiError
    expect(err.status).toBe(502)
    expect(err.message).toBe('No se pudo conectar con Custos')
  })

  it('traduce un fallo de red a ApiError con estado 0', async () => {
    stubFetch(new TypeError('Failed to fetch'))

    const err = (await api('/api/host').catch((e: unknown) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(0)
    expect(err.message).toBe('No se pudo conectar con Custos')
  })
})
