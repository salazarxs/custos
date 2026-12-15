import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { useHost } from '../api/host'
import { createQueryClient } from '../api/queryClient'
import { Sidebar } from '../components/Sidebar'
import { AuthGate } from './AuthGate'

type Handler = (init?: RequestInit) => Response | Promise<Response>

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } })
}

function mockApi(handlers: Record<string, Handler>) {
  const fn = vi.fn(async (url: string, init?: RequestInit) => {
    const key = `${init?.method ?? 'GET'} ${url}`
    const handler = handlers[key]
    if (!handler) throw new Error(`fetch inesperado: ${key}`)
    return handler(init)
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function callsTo(fn: ReturnType<typeof mockApi>, url: string) {
  return fn.mock.calls.filter(([u]) => u === url)
}

function renderGate(children: React.ReactNode = <p>Panel</p>) {
  render(
    <QueryClientProvider client={createQueryClient({ retry: false })}>
      <MemoryRouter>
        <AuthGate>{children}</AuthGate>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const loggedOut = { setup_required: false, authenticated: false }
const PASS = 'una-contraseña-larga'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AuthGate', () => {
  it('muestra la configuración inicial cuando falta el administrador', async () => {
    mockApi({ 'GET /api/auth/state': () => json(200, { setup_required: true, authenticated: false }) })
    renderGate()
    expect(await screen.findByRole('heading', { name: 'Crea tu cuenta de administrador' })).toBeInTheDocument()
  })

  it('muestra el login cuando no hay sesión', async () => {
    mockApi({ 'GET /api/auth/state': () => json(200, loggedOut) })
    renderGate()
    expect(await screen.findByRole('heading', { name: 'Inicia sesión' })).toBeInTheDocument()
    expect(screen.queryByText('Panel')).not.toBeInTheDocument()
  })

  it('muestra el contenido cuando hay sesión', async () => {
    mockApi({ 'GET /api/auth/state': () => json(200, { setup_required: false, authenticated: true, username: 'admin' }) })
    renderGate()
    expect(await screen.findByText('Panel')).toBeInTheDocument()
  })

  it('permite reintentar si no puede consultar el estado', async () => {
    let calls = 0
    mockApi({
      'GET /api/auth/state': () => (++calls === 1 ? json(500, { error: 'Error interno' }) : json(200, loggedOut)),
    })
    const user = userEvent.setup()
    renderGate()

    expect(await screen.findByRole('heading', { name: 'No se pudo conectar con Custos' })).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Reintentar' }))
    expect(await screen.findByRole('heading', { name: 'Inicia sesión' })).toBeInTheDocument()
  })

  it('vuelve al login si otra consulta recibe un 401 (sesión vencida)', async () => {
    let authenticated = true
    mockApi({
      'GET /api/auth/state': () => json(200, { setup_required: false, authenticated, username: authenticated ? 'admin' : undefined }),
      'GET /api/host': () => {
        authenticated = false
        return json(401, { error: 'No has iniciado sesión' })
      },
    })
    function HostProbe() {
      useHost()
      return <p>Panel</p>
    }
    renderGate(<HostProbe />)

    expect(await screen.findByRole('heading', { name: 'Inicia sesión' })).toBeInTheDocument()
  })
})

describe('LoginPage', () => {
  it('envía el JSON a /api/auth/login y entra al panel', async () => {
    let authenticated = false
    const fetchFn = mockApi({
      'GET /api/auth/state': () => json(200, { setup_required: false, authenticated }),
      'POST /api/auth/login': () => {
        authenticated = true
        return json(200, { username: 'admin' })
      },
    })
    const user = userEvent.setup()
    renderGate()

    await user.type(await screen.findByLabelText('Usuario'), 'admin')
    await user.type(screen.getByLabelText('Contraseña'), PASS)
    await user.click(screen.getByRole('button', { name: 'Entrar' }))

    expect(await screen.findByText('Panel')).toBeInTheDocument()
    const [calls] = [callsTo(fetchFn, '/api/auth/login')]
    expect(calls).toHaveLength(1)
    const init = calls[0][1]
    expect(init?.method).toBe('POST')
    expect(JSON.parse(init?.body as string)).toEqual({ username: 'admin', password: PASS })
  })

  it('muestra el error del servidor ante credenciales incorrectas (401)', async () => {
    mockApi({
      'GET /api/auth/state': () => json(200, loggedOut),
      'POST /api/auth/login': () => json(401, { error: 'Usuario o contraseña incorrectos' }),
    })
    const user = userEvent.setup()
    renderGate()

    await user.type(await screen.findByLabelText('Usuario'), 'admin')
    await user.type(screen.getByLabelText('Contraseña'), 'mala-contraseña')
    await user.click(screen.getByRole('button', { name: 'Entrar' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Usuario o contraseña incorrectos')
  })

  it('muestra el aviso de demasiados intentos (429)', async () => {
    mockApi({
      'GET /api/auth/state': () => json(200, loggedOut),
      'POST /api/auth/login': () => json(429, { error: 'Demasiados intentos. Prueba de nuevo en 12 min' }),
    })
    const user = userEvent.setup()
    renderGate()

    await user.type(await screen.findByLabelText('Usuario'), 'admin')
    await user.type(screen.getByLabelText('Contraseña'), PASS)
    await user.click(screen.getByRole('button', { name: 'Entrar' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('Demasiados intentos. Prueba de nuevo en 12 min')
  })

  it('avisa si no hay conexión con el servidor', async () => {
    mockApi({
      'GET /api/auth/state': () => json(200, loggedOut),
      'POST /api/auth/login': () => {
        throw new TypeError('Failed to fetch')
      },
    })
    const user = userEvent.setup()
    renderGate()

    await user.type(await screen.findByLabelText('Usuario'), 'admin')
    await user.type(screen.getByLabelText('Contraseña'), PASS)
    await user.click(screen.getByRole('button', { name: 'Entrar' }))

    expect(await screen.findByRole('alert')).toHaveTextContent('No se pudo conectar con Custos')
  })

  it('deshabilita el botón mientras la petición está en curso', async () => {
    mockApi({
      'GET /api/auth/state': () => json(200, loggedOut),
      'POST /api/auth/login': () => new Promise<Response>(() => {}),
    })
    const user = userEvent.setup()
    renderGate()

    await user.type(await screen.findByLabelText('Usuario'), 'admin')
    await user.type(screen.getByLabelText('Contraseña'), PASS)
    const button = screen.getByRole('button', { name: 'Entrar' })
    expect(button).toBeEnabled()
    await user.click(button)

    expect(button).toBeDisabled()
  })
})

describe('SetupPage', () => {
  const setupState = { setup_required: true, authenticated: false }

  async function fillSetup(user: ReturnType<typeof userEvent.setup>, password: string, repeat: string) {
    await user.type(await screen.findByLabelText('Usuario'), 'admin')
    await user.type(screen.getByLabelText('Contraseña'), password)
    await user.type(screen.getByLabelText('Repite la contraseña'), repeat)
    await user.click(screen.getByRole('button', { name: 'Crear cuenta' }))
  }

  it('no llama al servidor si las contraseñas no coinciden', async () => {
    const fetchFn = mockApi({ 'GET /api/auth/state': () => json(200, setupState) })
    const user = userEvent.setup()
    renderGate()

    await fillSetup(user, PASS, 'otra-contraseña-larga')

    expect(await screen.findByRole('alert')).toHaveTextContent('Las contraseñas no coinciden')
    expect(callsTo(fetchFn, '/api/auth/setup')).toHaveLength(0)
  })

  it('muestra el error de validación del servidor (400)', async () => {
    mockApi({
      'GET /api/auth/state': () => json(200, setupState),
      'POST /api/auth/setup': () => json(400, { error: 'La contraseña debe tener entre 8 y 128 caracteres' }),
    })
    const user = userEvent.setup()
    renderGate()

    await fillSetup(user, 'corta', 'corta')

    expect(await screen.findByRole('alert')).toHaveTextContent('La contraseña debe tener entre 8 y 128 caracteres')
  })

  it('crea la cuenta y entra al panel', async () => {
    let state: Record<string, unknown> = setupState
    const fetchFn = mockApi({
      'GET /api/auth/state': () => json(200, state),
      'POST /api/auth/setup': () => {
        state = { setup_required: false, authenticated: true, username: 'admin' }
        return json(201, { username: 'admin' })
      },
    })
    const user = userEvent.setup()
    renderGate()

    await fillSetup(user, PASS, PASS)

    expect(await screen.findByText('Panel')).toBeInTheDocument()
    const init = callsTo(fetchFn, '/api/auth/setup')[0][1]
    expect(init?.method).toBe('POST')
    expect(JSON.parse(init?.body as string)).toEqual({ username: 'admin', password: PASS })
  })
})

describe('Cerrar sesión', () => {
  it('llama a /api/auth/logout y vuelve al login', async () => {
    let authenticated = true
    const fetchFn = mockApi({
      'GET /api/auth/state': () => json(200, { setup_required: false, authenticated }),
      'GET /api/host': () => json(200, { hostname: 'home-server', os: 'Debian 12', uptime_seconds: 1_987_200 }),
      'POST /api/auth/logout': () => {
        authenticated = false
        return new Response(null, { status: 204 })
      },
    })
    const user = userEvent.setup()
    renderGate(<Sidebar />)

    await user.click(await screen.findByRole('button', { name: 'Cerrar sesión' }))

    expect(await screen.findByRole('heading', { name: 'Inicia sesión' })).toBeInTheDocument()
    expect(callsTo(fetchFn, '/api/auth/logout')).toHaveLength(1)
    expect(callsTo(fetchFn, '/api/auth/logout')[0][1]?.method).toBe('POST')
  })
})
