import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { containerMetric, hostMetrics } from '../../test/fixtures'
import { stubApi } from '../../test/fetchStub'
import { MetricsPage } from './MetricsPage'

// uPlot necesita canvas, que jsdom no tiene.
vi.mock('../../components/MetricChart', () => ({
  MetricChart: ({ label, series, limit }: { label: string; series: { label: string }[]; limit?: number }) => (
    <div data-testid="chart" aria-label={label}>
      {series.map((s) => s.label).join(',')}
      {limit ? ` límite ${limit}` : ''}
    </div>
  ),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const NBSP = ' '
const GB = 1024 ** 3

const minecraft = containerMetric()
const vault = containerMetric({
  name: 'vaultwarden',
  image: 'vaultwarden/server',
  state: 'restarting',
  cpu: 0,
  mem: 0,
  mem_limit: 0,
  net_rx: null,
  net_tx: null,
  restarts: 9,
  restarts_recent: 5,
})
const custos = containerMetric({ name: 'custos', image: 'custos:dev', cpu: 1.2, mem: 0.16 * GB, mem_limit: 0, net_rx: null, net_tx: null })

const history = (limit: number) => ({
  mem: { step_s: 900, t: [1, 2], v: [1, 2] },
  cpu: { step_s: 60, t: [1, 2], v: [3, 5.5] },
  mem_limit: limit,
  restarts_7d: 0,
  last_restart: null as number | null,
})

function api(extra: Record<string, unknown> = {}) {
  return stubApi({
    'GET /api/host': { hostname: 'home-server', os: 'Debian 12', uptime_seconds: 1987200 },
    'GET /api/metrics/host?range=24h': hostMetrics(),
    'GET /api/metrics/containers': { containers: [minecraft, custos, vault] },
    'GET /api/metrics/containers/minecraft': history(4 * GB),
    'GET /api/metrics/containers/custos': history(0),
    'GET /api/metrics/containers/vaultwarden': history(0),
    'GET /api/metrics/disks': [
      { mount: '/', device: 'nvme0n1p2', used: 712 * GB, total: 1000 * GB },
      { mount: '/mnt/datos', device: 'sda1', used: 1.9 * 1024 * GB, total: 4 * 1024 * GB },
      { mount: '/boot/efi', device: 'nvme0n1p1', used: 0.9 * GB, total: 1 * GB },
    ],
    ...extra,
  } as never)
}

function renderPage() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <MetricsPage />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('MetricsPage', () => {
  it('muestra el subtítulo con el hardware y las tarjetas del host', async () => {
    api()
    renderPage()

    expect(await screen.findByText(`home-server · Ryzen 5 5600G · 16${NBSP}GB · muestra cada 10 s`)).toBeInTheDocument()
    const stats = await screen.findByText('Carga 1 · 5 · 15 min')
    expect(stats).toBeInTheDocument()
    expect(screen.getByText(`23${NBSP}%`)).toBeInTheDocument()
    expect(screen.getByText(`+4 pts vs promedio 24 h`)).toBeInTheDocument()
    expect(screen.getByText('1,12')).toBeInTheDocument()
    expect(screen.getByText('0,98 · 0,87 · 12 hilos')).toBeInTheDocument()
    expect(screen.getByText(`54${NBSP}°C`)).toBeInTheDocument()
    expect(screen.getByText(`máx. 24 h 71${NBSP}°C`)).toBeInTheDocument()
    expect(screen.getByText(`4,2${NBSP}MB/s`)).toBeInTheDocument()
    expect(screen.getByText('Red eno1')).toBeInTheDocument()
  })

  it('sin sensor de temperatura muestra un guion y lo dice', async () => {
    api({
      'GET /api/metrics/host?range=24h': hostMetrics({
        current: { ...hostMetrics().current!, temp: null },
        stats: { cpu_avg_24h: 19, temp_max_24h: null },
      }),
    })
    renderPage()
    expect(await screen.findByText('sin sensor de temperatura')).toBeInTheDocument()
  })

  it('cambia de rango y vuelve a pedir la serie', async () => {
    const { calls } = api({ 'GET /api/metrics/host?range=1h': hostMetrics() })
    renderPage()
    await screen.findByText('Carga 1 · 5 · 15 min')
    expect(screen.getByRole('button', { name: '24 h' })).toHaveAttribute('aria-pressed', 'true')

    await userEvent.click(screen.getByRole('button', { name: '1 h' }))

    expect(screen.getByRole('button', { name: '1 h' })).toHaveAttribute('aria-pressed', 'true')
    await vi.waitFor(() => expect(calls.some((c) => c.path === '/api/metrics/host?range=1h')).toBe(true))
  })

  it('las pestañas cambian las series del gráfico', async () => {
    api()
    renderPage()
    const chart = await screen.findByLabelText('CPU de las últimas 24 horas')
    expect(chart).toHaveTextContent('CPU')

    await userEvent.click(screen.getByRole('tab', { name: 'Red' }))
    expect(await screen.findByLabelText('Red de las últimas 24 horas')).toHaveTextContent('Entrada,Salida')

    await userEvent.click(screen.getByRole('tab', { name: 'Disco I/O' }))
    expect(await screen.findByLabelText('Disco I/O de las últimas 24 horas')).toHaveTextContent('Lectura,Escritura')
  })

  it('sin muestras todavía lo explica en vez de dibujar un gráfico vacío', async () => {
    api({
      'GET /api/metrics/host?range=24h': hostMetrics({
        current: null,
        series: { ...hostMetrics().series, t: [], cpu: [], mem: [], net_rx: [], net_tx: [], disk_read: [], disk_write: [] },
      }),
    })
    renderPage()
    expect(await screen.findByText(/la primera llega en unos segundos/)).toBeInTheDocument()
    expect(screen.queryByLabelText('CPU de las últimas 24 horas')).not.toBeInTheDocument()
  })

  it('muestra el error de la API del host', async () => {
    api({ 'GET /api/metrics/host?range=24h': { status: 500, body: { error: 'Error interno' } } })
    renderPage()
    expect(await screen.findByRole('alert')).toHaveTextContent('Error interno')
  })

  describe('contenedores', () => {
    it('lista cada contenedor con su CPU, memoria, red y reinicios', async () => {
      api()
      renderPage()
      const table = await screen.findByRole('table')
      const rows = within(table).getAllByRole('row').slice(1)
      expect(rows).toHaveLength(3)

      const mc = within(rows[0])
      expect(mc.getByText('minecraft')).toBeInTheDocument()
      expect(mc.getByText('en ejecución')).toBeInTheDocument()
      expect(mc.getByText(`18,2${NBSP}%`)).toBeInTheDocument()
      expect(mc.getByText(`3,1${NBSP}GB`)).toBeInTheDocument()
      expect(mc.getByText(`/ 4,0${NBSP}GB`.replace(',0', ''), { exact: false })).toBeInTheDocument()
      expect(mc.getByText(`1,8 / 0,6${NBSP}MB/s`)).toBeInTheDocument()

      const cu = within(rows[1])
      expect(cu.getByText('/ sin límite', { exact: false })).toBeInTheDocument()
      expect(cu.getAllByText('—')).toHaveLength(1) // la red de un contenedor sin lectura

      const vw = within(rows[2])
      expect(vw.getByText('reiniciando')).toBeInTheDocument()
      expect(vw.getByText('5 en 10 min')).toBeInTheDocument()
      expect(vw.getAllByText('—')).toHaveLength(3) // CPU, memoria y red de uno que no corre
    })

    it('abre el historial del primero y cambia al elegir otro', async () => {
      const { calls } = api()
      renderPage()
      expect(await screen.findByRole('heading', { name: /Historial de minecraft/ })).toBeInTheDocument()
      expect(screen.getByText('estable')).toBeInTheDocument()
      expect(await screen.findByLabelText('Memoria de minecraft en los últimos 7 días')).toHaveTextContent(`límite ${4 * GB}`)
      expect(screen.getByText(`límite 4${NBSP}GB`)).toBeInTheDocument()
      expect(screen.getByText(`máx. 5,5${NBSP}%`)).toBeInTheDocument()

      await userEvent.click(screen.getByRole('button', { name: /custos/ }))

      expect(await screen.findByRole('heading', { name: /Historial de custos/ })).toBeInTheDocument()
      expect(screen.getByText('sin límite de memoria configurado')).toBeInTheDocument()
      expect(calls.some((c) => c.path === '/api/metrics/containers/custos')).toBe(true)
    })

    it('un contenedor que se reinicia lo avisa en su historial', async () => {
      api()
      renderPage()
      await screen.findByRole('table')
      await userEvent.click(screen.getByRole('button', { name: /vaultwarden/ }))
      expect(await screen.findByRole('link', { name: 'ver logs' })).toHaveAttribute('href', '/logs')
      expect(screen.getByText('5 reinicios en 10 min', { exact: false, selector: 'span' })).toBeInTheDocument()
    })

    it('avisa de una posible fuga de memoria', async () => {
      const mem = { step_s: 900, t: [0, 7 * 86_400], v: [2.4 * GB, 3.1 * GB] }
      api({ 'GET /api/metrics/containers/minecraft': { ...history(4 * GB), mem } })
      renderPage()
      expect(await screen.findByText(`memoria +717${NBSP}MB en 7 d sin reinicios · posible fuga`)).toBeInTheDocument()
    })

    it('cuenta los reinicios antiguos en vez de avisar de fuga', async () => {
      const mem = { step_s: 900, t: [0, 7 * 86_400], v: [2.4 * GB, 3.1 * GB] }
      const last_restart = Math.floor(Date.now() / 1000) - 6 * 86_400 - 60
      api({ 'GET /api/metrics/containers/minecraft': { ...history(4 * GB), mem, restarts_7d: 1, last_restart } })
      renderPage()
      expect(await screen.findByText(`1 reinicio hace${NBSP}6${NBSP}d`)).toBeInTheDocument()
    })

    it('sin acceso a Docker muestra el motivo en lugar de la tabla', async () => {
      api({ 'GET /api/metrics/containers': { docker_error: 'no hay un socket de Docker en /var/run/docker.sock', containers: [] } })
      renderPage()
      expect(await screen.findByText(/Sin acceso a Docker: no hay un socket de Docker/)).toBeInTheDocument()
      expect(screen.queryByRole('table')).not.toBeInTheDocument()
    })

    it('con Docker sin contenedores lo dice', async () => {
      api({ 'GET /api/metrics/containers': { containers: [] } })
      renderPage()
      expect(await screen.findByText('Todavía no hay contenedores que mostrar.')).toBeInTheDocument()
    })
  })

  describe('discos', () => {
    it('muestra el uso y avisa desde el 70 %', async () => {
      api()
      renderPage()
      expect(await screen.findByText(`71${NBSP}%`)).toBeInTheDocument()
      expect(screen.getByText(`712 de 1000${NBSP}GB · aviso desde 70${NBSP}%`)).toBeInTheDocument()
      expect(screen.getByText(`1,9 de 4${NBSP}TB`)).toBeInTheDocument()
      // jsdom no resuelve var(): se comprueba el estilo escrito.
      expect(screen.getByText(`90${NBSP}%`).getAttribute('style')).toContain('var(--down-log)')
      expect(screen.getByText(`71${NBSP}%`).getAttribute('style')).toContain('var(--warn)')
      expect(screen.getByText('La salud física de los discos (SMART) queda fuera de este MVP')).toBeInTheDocument()
    })
  })
})
