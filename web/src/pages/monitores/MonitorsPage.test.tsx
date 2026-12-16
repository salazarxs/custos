import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Monitor } from '../../api/monitors'
import { monitor } from '../../test/fixtures'
import { stubApi } from '../../test/fetchStub'
import { MonitorsPage } from './MonitorsPage'

// uPlot necesita canvas, que jsdom no tiene.
vi.mock('../../components/LatencyChart', () => ({
  LatencyChart: ({ points }: { points: unknown[] }) => <div data-testid="chart">{points.length} puntos</div>,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const vault = monitor({ id: 1, name: 'Vaultwarden', status: 'down', latency_ms: null, message: 'HTTP 502 Bad Gateway', bars: ['up', 'down', 'down'] })
const nginx = monitor({ id: 2, name: 'Nginx proxy', status: 'up', cert_warn: true, cert_expires: new Date(Date.now() + 12.5 * 86_400_000).toISOString() })
const minecraft = monitor({ id: 3, name: 'Minecraft', kind: 'tcp', target: '192.168.1.10:25565', settings: {}, status: 'slow', latency_ms: 612 })
const cloudflared = monitor({ id: 4, name: 'cloudflared', kind: 'docker', target: 'cloudflared', settings: {}, latency_ms: null })
const paused = monitor({ id: 5, name: 'Kodi', paused: true, status: 'paused' })

function api(monitors: Monitor[], extra: Record<string, unknown> = {}) {
  const routes: Record<string, unknown> = { 'GET /api/monitors': monitors }
  for (const m of monitors) {
    routes[`GET /api/monitors/${m.id}`] = {
      ...m,
      stats: { avg_24h_ms: 41, uptime_24h: 97.8, uptime_30d: 98.71 },
    }
    routes[`GET /api/monitors/${m.id}/latency`] = [
      { t: '2026-12-15T10:00:00Z', ms: 30, down: false },
      { t: '2026-12-15T10:15:00Z', ms: 35, down: false },
    ]
    routes[`GET /api/monitors/${m.id}/events?limit=20`] = [
      { id: 1, monitor_id: m.id, ts: new Date().toISOString(), kind: 'down', message: 'Caído · HTTP 502 Bad Gateway' },
    ]
  }
  return stubApi({ ...routes, ...extra } as never)
}

function renderPage(path = '/monitores') {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/monitores" element={<MonitorsPage />} />
          <Route path="/monitores/:id" element={<MonitorsPage />} />
          <Route path="/monitores/nuevo" element={<p>formulario nuevo</p>} />
          <Route path="/monitores/:id/editar" element={<p>formulario editar</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('MonitorsPage', () => {
  it('lista los monitores con su tipo, destino y estado', async () => {
    api([vault, nginx, minecraft, cloudflared])
    renderPage()

    const list = await screen.findByRole('region', { name: 'Lista de monitores' })
    const rows = within(list).getAllByRole('button')
    expect(rows).toHaveLength(4)
    expect(rows[0]).toHaveTextContent('Vaultwarden')
    expect(rows[0]).toHaveTextContent('HTTPS · https://svc1.casa.lan')
    expect(rows[0]).toHaveTextContent('caído')
    expect(rows[2]).toHaveTextContent('TCP · 192.168.1.10:25565')
    expect(rows[2]).toHaveTextContent('lento')
    expect(rows[3]).toHaveTextContent('Docker · contenedor cloudflared')
  })

  it('muestra los degradados y los cuenta entre los que tienen aviso', async () => {
    api([nginx, monitor({ id: 6, name: 'Gitea', status: 'degraded' }), monitor({ id: 7, name: 'Ok' })])
    renderPage()

    const list = await screen.findByRole('region', { name: 'Lista de monitores' })
    expect(within(list).getAllByRole('button')[1]).toHaveTextContent('degradado')
    await userEvent.click(screen.getByRole('button', { name: /Con aviso/ }))
    expect(within(list).getAllByRole('button')).toHaveLength(2)
  })

  it('resume cuántas sondas hay y cada cuánto corren', async () => {
    api([vault, nginx])
    renderPage()
    expect(await screen.findByText(/2 sondas · HTTP, TCP, gRPC, ping, DNS y contenedores · cada 1\s+min/)).toBeInTheDocument()
  })

  it('selecciona el primero y muestra su detalle con estadísticas', async () => {
    api([vault, nginx])
    renderPage()

    const detail = await screen.findByRole('region', { name: 'Vaultwarden' })
    // Testing Library normaliza los espacios (también el de no separación) al comparar el texto de la página.
    expect(await within(detail).findByText('97,8 %')).toBeInTheDocument()
    expect(within(detail).getByText('98,71 %')).toBeInTheDocument()
    expect(within(detail).getByText('41 ms')).toBeInTheDocument()
    expect(await within(detail).findByText('Caído · HTTP 502 Bad Gateway')).toBeInTheDocument()
    expect(await within(detail).findByTestId('chart')).toHaveTextContent('2 puntos')
  })

  it('un monitor sin datos muestra "—" y no un 100 %', async () => {
    const fresh = monitor({ id: 9, name: 'Nuevo', status: 'unknown', latency_ms: null, last_check_at: null, bars: [] })
    stubApi({
      'GET /api/monitors': [fresh],
      'GET /api/monitors/9': { ...fresh, stats: { avg_24h_ms: null, uptime_24h: null, uptime_30d: null } },
      'GET /api/monitors/9/latency': [{ t: '2026-12-15T10:00:00Z', ms: null, down: false }],
      'GET /api/monitors/9/events?limit=20': [],
    })
    renderPage()

    const detail = await screen.findByRole('region', { name: 'Nuevo' })
    expect(within(detail).getAllByText('—')).toHaveLength(5)
    expect(within(detail).queryByText(/100/)).not.toBeInTheDocument()
    expect(await within(detail).findByText(/Todavía no hay mediciones/)).toBeInTheDocument()
    expect(await within(detail).findByText('Sin eventos todavía.')).toBeInTheDocument()
  })

  it('si los eventos no cargan lo dice en vez de afirmar que no hay', async () => {
    api([vault], { 'GET /api/monitors/1/events?limit=20': { status: 500, body: { error: 'Error interno' } } })
    renderPage()

    const detail = await screen.findByRole('region', { name: 'Vaultwarden' })
    expect(await within(detail).findByText('No se pudieron cargar los eventos.')).toBeInTheDocument()
    expect(within(detail).queryByText('Sin eventos todavía.')).not.toBeInTheDocument()
  })

  it('si la serie no carga lo dice en vez de afirmar que no hay mediciones', async () => {
    api([vault], { 'GET /api/monitors/1/latency': { status: 500, body: { error: 'Error interno' } } })
    renderPage()

    const detail = await screen.findByRole('region', { name: 'Vaultwarden' })
    expect(await within(detail).findByText('No se pudo cargar el gráfico.')).toBeInTheDocument()
  })

  it('un contenedor explica que no mide tiempo de respuesta', async () => {
    api([cloudflared])
    renderPage()
    expect(await screen.findByText(/no mide tiempo de respuesta/)).toBeInTheDocument()
  })

  it('el id de la URL elige el monitor del detalle', async () => {
    api([vault, nginx])
    renderPage('/monitores/2')

    expect(await screen.findByRole('region', { name: 'Nginx proxy' })).toBeInTheDocument()
    const rows = within(screen.getByRole('region', { name: 'Lista de monitores' })).getAllByRole('button')
    expect(rows[1]).toHaveAttribute('aria-pressed', 'true')
    expect(rows[0]).toHaveAttribute('aria-pressed', 'false')
  })

  it('un id que ya no existe cae al primero de la lista', async () => {
    api([vault])
    renderPage('/monitores/999')
    expect(await screen.findByRole('region', { name: 'Vaultwarden' })).toBeInTheDocument()
  })

  it('al pulsar una fila cambia el detalle', async () => {
    api([vault, nginx])
    renderPage()
    await screen.findByRole('region', { name: 'Vaultwarden' })

    await userEvent.click(within(screen.getByRole('region', { name: 'Lista de monitores' })).getByRole('button', { name: /Nginx proxy/ }))
    expect(await screen.findByRole('region', { name: 'Nginx proxy' })).toBeInTheDocument()
  })

  it('los filtros cuentan y filtran por estado', async () => {
    api([vault, nginx, minecraft, paused])
    renderPage()
    const group = await screen.findByRole('group', { name: 'Filtrar por estado' })

    expect(within(group).getByRole('button', { name: /Todos/ })).toHaveTextContent('4')
    expect(within(group).getByRole('button', { name: /Caídos/ })).toHaveTextContent('1')
    // lento (Minecraft) y certificado por vencer (Nginx) cuentan como "con aviso"
    expect(within(group).getByRole('button', { name: /Con aviso/ })).toHaveTextContent('2')
    expect(within(group).getByRole('button', { name: /Pausados/ })).toHaveTextContent('1')

    await userEvent.click(within(group).getByRole('button', { name: /Con aviso/ }))
    const rows = within(screen.getByRole('region', { name: 'Lista de monitores' })).getAllByRole('button')
    expect(rows.map((r) => r.textContent)).toEqual([expect.stringContaining('Nginx proxy'), expect.stringContaining('Minecraft')])
    expect(within(group).getByRole('button', { name: /Con aviso/ })).toHaveAttribute('aria-pressed', 'true')
  })

  it('busca por nombre y por destino, sin distinguir mayúsculas', async () => {
    api([vault, nginx, minecraft])
    renderPage()
    await screen.findByRole('region', { name: 'Lista de monitores' })

    await userEvent.type(screen.getByRole('searchbox'), '25565')
    let rows = within(screen.getByRole('region', { name: 'Lista de monitores' })).getAllByRole('button')
    expect(rows).toHaveLength(1)
    expect(rows[0]).toHaveTextContent('Minecraft')

    await userEvent.clear(screen.getByRole('searchbox'))
    await userEvent.type(screen.getByRole('searchbox'), 'VAULT')
    rows = within(screen.getByRole('region', { name: 'Lista de monitores' })).getAllByRole('button')
    expect(rows).toHaveLength(1)
  })

  it('avisa cuando el filtro no deja nada', async () => {
    api([vault])
    renderPage()
    await screen.findByRole('region', { name: 'Lista de monitores' })

    await userEvent.type(screen.getByRole('searchbox'), 'zzz')
    expect(screen.getByText('Ningún monitor coincide con el filtro.')).toBeInTheDocument()
  })

  it('sin monitores invita a crear el primero', async () => {
    api([])
    renderPage()

    expect(await screen.findByText('Ninguna sonda todavía')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Crea el primero' })).toHaveAttribute('href', '/monitores/nuevo')
    expect(screen.queryByRole('searchbox')).not.toBeInTheDocument()
  })

  it('muestra el error del servidor si la lista no carga', async () => {
    stubApi({ 'GET /api/monitors': { status: 500, body: { error: 'Error interno' } } })
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent('Error interno')
  })

  it('"Probar ahora" muestra el veredicto y el desglose', async () => {
    const { calls } = api([vault], {
      'POST /api/monitors/1/test': {
        ok: true,
        latency_ms: 38,
        message: 'HTTP 200',
        meta: 'certificado válido 64 d más · TLS 1.3',
        phases: [
          { label: 'DNS', start_ms: 0, ms: 2 },
          { label: 'Respuesta', start_ms: 2, ms: 36 },
        ],
        raw: 'HTTP/2.0 200 OK',
      },
    })
    renderPage()
    await screen.findByRole('region', { name: 'Vaultwarden' })

    await userEvent.click(screen.getByRole('button', { name: 'Probar ahora' }))
    expect(await screen.findByText('HTTP 200 · 38 ms')).toBeInTheDocument()
    expect(screen.getByText('certificado válido 64 d más · TLS 1.3')).toBeInTheDocument()
    expect(screen.getByText('Respuesta', { selector: 'span' })).toBeInTheDocument()
    expect(screen.getByText('HTTP/2.0 200 OK')).toBeInTheDocument()
    expect(calls.filter((c) => c.method === 'POST')).toHaveLength(1)
  })

  it('si la prueba falla muestra el mensaje del servidor', async () => {
    api([vault], { 'POST /api/monitors/1/test': { status: 429, body: { error: 'Hay demasiadas pruebas en curso. Espera un momento' } } })
    renderPage()
    await screen.findByRole('region', { name: 'Vaultwarden' })

    await userEvent.click(screen.getByRole('button', { name: 'Probar ahora' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Hay demasiadas pruebas en curso')
  })

  it('Pausar y Reanudar llaman al endpoint correcto', async () => {
    const { calls } = api([vault, paused], {
      'POST /api/monitors/1/pause': { ...vault, paused: true, status: 'paused' },
      'POST /api/monitors/5/resume': { ...paused, paused: false },
    })
    renderPage()
    await screen.findByRole('region', { name: 'Vaultwarden' })

    await userEvent.click(screen.getByRole('button', { name: 'Pausar' }))
    expect(calls).toContainEqual({ method: 'POST', path: '/api/monitors/1/pause', body: undefined })

    await userEvent.click(within(screen.getByRole('region', { name: 'Lista de monitores' })).getByRole('button', { name: /Kodi/ }))
    await userEvent.click(await screen.findByRole('button', { name: 'Reanudar' }))
    expect(calls).toContainEqual({ method: 'POST', path: '/api/monitors/5/resume', body: undefined })
  })

  it('Editar y Nuevo monitor enlazan a sus formularios', async () => {
    api([vault])
    renderPage()
    await screen.findByRole('region', { name: 'Vaultwarden' })

    expect(screen.getByRole('link', { name: 'Editar' })).toHaveAttribute('href', '/monitores/1/editar')
    expect(screen.getByRole('link', { name: /Nuevo monitor/ })).toHaveAttribute('href', '/monitores/nuevo')
  })

  it('la configuración usa la redacción del mockup', async () => {
    api([minecraft])
    renderPage()

    const detail = await screen.findByRole('region', { name: 'Minecraft' })
    expect(within(detail).getByText('puerto abierto')).toBeInTheDocument()
    expect(within(detail).getByText('3 antes de avisar')).toBeInTheDocument()
    expect(within(detail).getByText('Mantenimiento')).toBeInTheDocument()
    expect(within(detail).getAllByText('Llega con las alertas')).toHaveLength(2)
  })
})
