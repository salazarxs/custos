import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Sidebar } from './Sidebar'

type Host = { hostname: string; os: string; uptime_seconds: number }

function stubHost(host: Host | { status: number }) {
  const response =
    'status' in host
      ? new Response(JSON.stringify({ error: 'Error interno' }), { status: host.status })
      : new Response(JSON.stringify(host), { status: 200, headers: { 'Content-Type': 'application/json' } })
  vi.stubGlobal('fetch', vi.fn(async () => response))
}

function renderSidebar(route = '/') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[route]}>
        <Sidebar />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

const debian: Host = { hostname: 'home-server', os: 'Debian 12', uptime_seconds: 1_987_200 }

describe('Sidebar', () => {
  it('muestra los seis enlaces en orden dentro de la navegación principal', () => {
    stubHost(debian)
    renderSidebar()

    const nav = screen.getByRole('navigation', { name: 'Navegación principal' })
    const names = within(nav)
      .getAllByRole('link')
      .slice(0, 6)
      .map((a) => a.textContent)
    expect(names).toEqual(['Resumen', 'Monitores', 'Métricas', 'Logs', 'Alertas', 'Página de estado'])
  })

  it('marca solo la ruta actual con aria-current', () => {
    stubHost(debian)
    renderSidebar('/logs')

    expect(screen.getByRole('link', { name: 'Logs' })).toHaveAttribute('aria-current', 'page')
    expect(document.querySelectorAll('[aria-current="page"]')).toHaveLength(1)
  })

  it('Resumen solo está activo en la raíz, no en sus hijas', () => {
    stubHost(debian)
    renderSidebar('/monitores')

    expect(screen.getByRole('link', { name: 'Resumen' })).not.toHaveAttribute('aria-current')
    expect(screen.getByRole('link', { name: 'Monitores' })).toHaveAttribute('aria-current', 'page')
  })

  it('muestra los datos del host que entrega la API', async () => {
    stubHost(debian)
    renderSidebar()

    expect(await screen.findByText('home-server')).toBeInTheDocument()
    expect((await screen.findByText(/arriba/)).textContent).toBe('Debian 12 · arriba 23 d')
  })

  it('omite los datos desconocidos del host', async () => {
    stubHost({ hostname: 'home-server', os: '', uptime_seconds: 0 })
    renderSidebar()

    expect(await screen.findByText('home-server')).toBeInTheDocument()
    expect(screen.queryByText(/arriba/)).not.toBeInTheDocument()
    expect(screen.queryByText(/·/)).not.toBeInTheDocument()
  })

  it('muestra "Sin datos" si la petición del host falla', async () => {
    stubHost({ status: 500 })
    renderSidebar()

    expect(await screen.findByText('Sin datos')).toBeInTheDocument()
  })

  it('la tarjeta de heartbeat enlaza a Alertas', () => {
    stubHost(debian)
    renderSidebar()

    expect(screen.getByText('Sin heartbeat externo')).toBeInTheDocument()
    expect(screen.getByText('Si este servidor se apaga, Custos no puede avisarte')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Configurar' })).toHaveAttribute('href', '/alertas')
  })
})
