import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { afterEach, describe, expect, it } from 'vitest'
import { vi } from 'vitest'
import { monitor } from '../../test/fixtures'
import { stubApi, type Call } from '../../test/fetchStub'
import { MonitorFormPage, detectionText } from './MonitorForm'

afterEach(() => {
  vi.unstubAllGlobals()
})

function renderForm(path: string) {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[path]}>
        <Routes>
          <Route path="/monitores" element={<p>lista de monitores</p>} />
          <Route path="/monitores/:id" element={<p>detalle del monitor</p>} />
          <Route path="/monitores/nuevo" element={<MonitorFormPage />} />
          <Route path="/monitores/:id/editar" element={<MonitorFormPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const created = monitor({ id: 7 })
const posted = (calls: Call[], path: string) => calls.filter((c) => c.method === 'POST' && c.path === path)

describe('MonitorForm · nuevo', () => {
  it('empieza en HTTP con los valores del mockup', () => {
    stubApi({})
    renderForm('/monitores/nuevo')

    expect(screen.getByRole('heading', { name: 'Nuevo monitor' })).toBeInTheDocument()
    expect(screen.getByRole('radio', { name: /HTTP o HTTPS/ })).toHaveAttribute('aria-checked', 'true')
    expect(screen.getByLabelText('Códigos aceptados')).toHaveValue('200–299')
    expect(screen.getByLabelText('Intervalo')).toHaveValue('60')
    expect(screen.getByLabelText('Timeout')).toHaveValue('10')
    expect(screen.getByLabelText('Reintentos antes de avisar')).toHaveValue('3')
  })

  it('cada tipo muestra sus propios campos', async () => {
    stubApi({ 'GET /api/docker/containers': ['nginx'] })
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    expect(screen.getByLabelText('URL')).toBeInTheDocument()
    expect(screen.getByLabelText('Método')).toBeInTheDocument()

    await user.click(screen.getByRole('radio', { name: /TCP/ }))
    expect(screen.getByLabelText('Host y puerto')).toBeInTheDocument()
    expect(screen.queryByLabelText('Método')).not.toBeInTheDocument()

    await user.click(screen.getByRole('radio', { name: /Ping/ }))
    expect(screen.getByLabelText('Host')).toBeInTheDocument()

    await user.click(screen.getByRole('radio', { name: /DNS/ }))
    expect(screen.getByLabelText('Nombre a resolver')).toBeInTheDocument()
    expect(screen.getByLabelText(/Servidor DNS/)).toBeInTheDocument()
    expect(screen.getByLabelText('Registro')).toBeInTheDocument()

    await user.click(screen.getByRole('radio', { name: /Contenedor/ }))
    expect(screen.getByLabelText('Contenedor')).toBeInTheDocument()
    expect(screen.getByText(/Cuenta como caído si el contenedor no está en/)).toBeInTheDocument()
  })

  it('cambiar de tipo limpia el destino pero conserva el nombre', async () => {
    stubApi({})
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    await user.type(screen.getByLabelText('Nombre'), 'Mi servicio')
    await user.type(screen.getByLabelText('URL'), 'https://a.lan')
    await user.click(screen.getByRole('radio', { name: /TCP/ }))

    expect(screen.getByLabelText('Nombre')).toHaveValue('Mi servicio')
    expect(screen.getByLabelText('Host y puerto')).toHaveValue('')
  })

  it('sugiere los contenedores que hay en Docker', async () => {
    stubApi({ 'GET /api/docker/containers': ['nginx', 'pihole'] })
    renderForm('/monitores/nuevo')
    await userEvent.click(screen.getByRole('radio', { name: /Contenedor/ }))

    await waitFor(() => expect(document.querySelectorAll('#contenedores option')).toHaveLength(2))
    expect(document.querySelector('#contenedores option')).toHaveAttribute('value', 'nginx')
  })

  it('guarda con los valores del formulario y va al detalle', async () => {
    const { calls } = stubApi({ 'POST /api/monitors': created })
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    await user.type(screen.getByLabelText('Nombre'), 'Vaultwarden')
    await user.type(screen.getByLabelText('URL'), '  https://vault.casa.lan ')
    await user.type(screen.getByLabelText(/Palabra clave/), 'Bitwarden')
    await user.selectOptions(screen.getByLabelText('Intervalo'), '300')
    await user.selectOptions(screen.getByLabelText('Reintentos antes de avisar'), '5')
    await user.click(screen.getByRole('button', { name: 'Guardar monitor' }))

    expect(await screen.findByText('detalle del monitor')).toBeInTheDocument()
    expect(posted(calls, '/api/monitors')[0].body).toEqual({
      name: 'Vaultwarden',
      kind: 'http',
      target: 'https://vault.casa.lan',
      settings: {
        method: 'GET',
        accepted_codes: '200–299',
        keyword: 'Bitwarden',
        follow_redirects: true,
        ignore_tls: false,
        cert_warn_days: 14,
      },
      interval_s: 300,
      timeout_s: 10,
      retries: 5,
      recover_after: 1,
      slow_ms: 500,
    })
  })

  it('un monitor TCP no envía las opciones de HTTP', async () => {
    const { calls } = stubApi({ 'POST /api/monitors': created })
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    await user.click(screen.getByRole('radio', { name: /TCP/ }))
    await user.type(screen.getByLabelText('Nombre'), 'Minecraft')
    await user.type(screen.getByLabelText('Host y puerto'), '192.168.1.10:25565')
    await user.click(screen.getByRole('button', { name: 'Guardar monitor' }))

    await screen.findByText('detalle del monitor')
    expect(posted(calls, '/api/monitors')[0].body).toMatchObject({ kind: 'tcp', target: '192.168.1.10:25565', settings: {} })
  })

  it('un monitor DNS envía servidor, registro y respuesta esperada', async () => {
    const { calls } = stubApi({ 'POST /api/monitors': created })
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    await user.click(screen.getByRole('radio', { name: /DNS/ }))
    await user.type(screen.getByLabelText('Nombre'), 'Pi-hole')
    await user.type(screen.getByLabelText('Nombre a resolver'), 'casa.lan')
    await user.type(screen.getByLabelText(/Servidor DNS/), '192.168.1.2')
    await user.selectOptions(screen.getByLabelText('Registro'), 'AAAA')
    await user.type(screen.getByLabelText(/Respuesta esperada/), '192.168.1.10')
    await user.click(screen.getByRole('button', { name: 'Guardar monitor' }))

    await screen.findByText('detalle del monitor')
    expect(posted(calls, '/api/monitors')[0].body).toMatchObject({
      kind: 'dns',
      settings: { dns_server: '192.168.1.2', record_type: 'AAAA', expected: '192.168.1.10' },
    })
  })

  it('muestra el error de validación del servidor y se queda en el formulario', async () => {
    stubApi({ 'POST /api/monitors': { status: 400, body: { error: 'Ponle un nombre al monitor' } } })
    renderForm('/monitores/nuevo')

    await userEvent.click(screen.getByRole('button', { name: 'Guardar monitor' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Ponle un nombre al monitor')
    expect(screen.getByRole('heading', { name: 'Nuevo monitor' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Guardar monitor' })).toBeEnabled()
  })

  it('el certificado y TLS solo se pueden configurar con https://', async () => {
    stubApi({})
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()
    const cert = screen.getByRole('checkbox', { name: /Avisar si el certificado vence/ })
    const selfSigned = screen.getByRole('checkbox', { name: /autofirmados/ })

    expect(cert).toBeEnabled()
    await user.selectOptions(screen.getByLabelText('Protocolo'), 'http://')
    expect(cert).toBeDisabled()
    expect(selfSigned).toBeDisabled()
    await user.selectOptions(screen.getByLabelText('Protocolo'), 'https://')
    expect(cert).toBeEnabled()
    expect(selfSigned).toBeEnabled()
  })

  it('antepone el protocolo elegido y no lo duplica al pegar una URL completa', async () => {
    const { calls } = stubApi({ 'POST /api/monitors': created })
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()
    const url = screen.getByLabelText('URL')

    await user.click(url)
    await user.paste('HTTP://a.lan')
    expect(url).toHaveValue('a.lan')
    expect(screen.getByLabelText('Protocolo')).toHaveValue('http://')

    await user.click(screen.getByRole('button', { name: 'Guardar monitor' }))
    await screen.findByText('detalle del monitor')
    expect(posted(calls, '/api/monitors')[0].body).toMatchObject({ target: 'http://a.lan' })
  })

  it('al editar un monitor HTTP separa el protocolo de la URL', async () => {
    stubApi({ 'GET /api/monitors/5': { ...created, id: 5, kind: 'http', target: 'http://x.lan' } })
    renderForm('/monitores/5/editar')

    expect(await screen.findByLabelText('URL')).toHaveValue('x.lan')
    expect(screen.getByLabelText('Protocolo')).toHaveValue('http://')
  })

  it('bajar el intervalo ajusta el timeout para que siga siendo menor', async () => {
    stubApi({})
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    await user.selectOptions(screen.getByLabelText('Timeout'), '30')
    await user.selectOptions(screen.getByLabelText('Intervalo'), '30')
    expect(screen.getByLabelText('Timeout')).toHaveValue('10')
    expect(within(screen.getByLabelText('Timeout')).getByRole('option', { name: /^30\su?s$/ })).toBeDisabled()
  })

  it('explica en cuánto tiempo se avisa una caída', async () => {
    stubApi({})
    renderForm('/monitores/nuevo')
    expect(screen.getByText(/una caída se avisa entre 2 y 3 min después de empezar/)).toBeInTheDocument()

    await userEvent.selectOptions(screen.getByLabelText('Reintentos antes de avisar'), '1')
    expect(screen.getByText(/una caída se avisa hasta 1 min después de empezar/)).toBeInTheDocument()
  })

  it('los canales de aviso aparecen deshabilitados', () => {
    stubApi({})
    renderForm('/monitores/nuevo')
    expect(screen.getByRole('checkbox', { name: 'Telegram' })).toBeDisabled()
    expect(screen.getByRole('checkbox', { name: 'Email' })).toBeDisabled()
  })

  it('Cancelar vuelve a la lista', () => {
    stubApi({})
    renderForm('/monitores/nuevo')
    expect(screen.getByRole('link', { name: 'Cancelar' })).toHaveAttribute('href', '/monitores')
  })
})

describe('MonitorForm · probar ahora', () => {
  const result = {
    ok: true,
    latency_ms: 3,
    message: 'Puerto abierto',
    meta: 'conexión aceptada y cerrada',
    phases: [
      { label: 'DNS', start_ms: 0, ms: 0.2 },
      { label: 'Conexión', start_ms: 0.2, ms: 2.8 },
    ],
    raw: 'connect 192.168.1.10:25565 → ok (3 ms)',
  }

  it('prueba el borrador sin guardarlo y muestra el desglose', async () => {
    const { calls } = stubApi({ 'POST /api/monitors/test': result })
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    expect(screen.getByText(/sin guardar el monitor/)).toBeInTheDocument()
    await user.click(screen.getByRole('radio', { name: /TCP/ }))
    await user.type(screen.getByLabelText('Host y puerto'), '192.168.1.10:25565')
    await user.click(screen.getByRole('button', { name: 'Probar ahora' }))

    expect(await screen.findByText('Puerto abierto · 3 ms')).toBeInTheDocument()
    expect(screen.getByText('conexión aceptada y cerrada')).toBeInTheDocument()
    expect(screen.getByText('Conexión', { selector: 'span' })).toBeInTheDocument()
    expect(screen.getByText('connect 192.168.1.10:25565 → ok (3 ms)')).toBeInTheDocument()
    expect(posted(calls, '/api/monitors/test')[0].body).toMatchObject({ kind: 'tcp', target: '192.168.1.10:25565' })
    expect(posted(calls, '/api/monitors')).toHaveLength(0)
  })

  it('muestra el error de validación del borrador', async () => {
    stubApi({ 'POST /api/monitors/test': { status: 400, body: { error: 'La URL debe empezar por http:// o https://' } } })
    renderForm('/monitores/nuevo')

    await userEvent.click(screen.getByRole('button', { name: 'Probar ahora' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('La URL debe empezar')
  })

  it('un resultado fallido se muestra como fallido', async () => {
    stubApi({
      'POST /api/monitors/test': { ok: false, latency_ms: 0, message: 'conexión rechazada', phases: [], raw: '' },
    })
    renderForm('/monitores/nuevo')

    await userEvent.click(screen.getByRole('button', { name: 'Probar ahora' }))
    expect(await screen.findByText('conexión rechazada')).toBeInTheDocument()
    expect(screen.getByText('La prueba falló')).toBeInTheDocument()
  })
})

describe('MonitorForm · gRPC', () => {
  it('envía servicio, TLS y el umbral de recuperación', async () => {
    const { calls } = stubApi({ 'POST /api/monitors': monitor({ id: 9, kind: 'grpc' }) })
    renderForm('/monitores/nuevo')
    const user = userEvent.setup()

    await user.click(screen.getByRole('radio', { name: /gRPC/ }))
    await user.type(screen.getByLabelText('Nombre'), 'API')
    await user.type(screen.getByLabelText('Host y puerto'), 'api:50051')
    await user.type(screen.getByLabelText(/Servicio/), 'pkg.Api')
    await user.click(screen.getByLabelText('Usar TLS'))
    await user.selectOptions(screen.getByLabelText('Éxitos para marcar recuperado'), '3')
    await user.click(screen.getByRole('button', { name: 'Guardar monitor' }))

    await screen.findByText('detalle del monitor')
    expect(calls.find((c) => c.method === 'POST')?.body).toMatchObject({
      kind: 'grpc',
      target: 'api:50051',
      recover_after: 3,
      settings: { grpc_service: 'pkg.Api', grpc_tls: true },
    })
  })
})

describe('MonitorForm · editar', () => {
  const existing = monitor({
    id: 4,
    name: 'Pi-hole',
    kind: 'dns',
    target: 'casa.lan',
    settings: { dns_server: '192.168.1.2:53', record_type: 'A', expected: '192.168.1.10' },
    interval_s: 300,
    timeout_s: 5,
    retries: 2,
    slow_ms: 800,
  })

  it('carga los valores del monitor', async () => {
    stubApi({ 'GET /api/monitors/4': existing })
    renderForm('/monitores/4/editar')

    expect(await screen.findByRole('heading', { name: 'Editar monitor' })).toBeInTheDocument()
    expect(screen.getByLabelText('Nombre')).toHaveValue('Pi-hole')
    expect(screen.getByLabelText('Nombre a resolver')).toHaveValue('casa.lan')
    expect(screen.getByLabelText(/Servidor DNS/)).toHaveValue('192.168.1.2:53')
    expect(screen.getByLabelText('Intervalo')).toHaveValue('300')
    expect(screen.getByLabelText('Reintentos antes de avisar')).toHaveValue('2')
    expect(screen.getByRole('link', { name: 'Cancelar' })).toHaveAttribute('href', '/monitores/4')
  })

  it('guarda con PUT y conserva el umbral de lentitud que no se edita', async () => {
    const { calls } = stubApi({ 'GET /api/monitors/4': existing, 'PUT /api/monitors/4': existing })
    renderForm('/monitores/4/editar')
    const user = userEvent.setup()

    await user.clear(await screen.findByLabelText('Nombre'))
    await user.type(screen.getByLabelText('Nombre'), 'DNS de casa')
    await user.click(screen.getByRole('button', { name: 'Guardar monitor' }))

    await screen.findByText('detalle del monitor')
    const put = calls.find((c) => c.method === 'PUT')
    expect(put?.path).toBe('/api/monitors/4')
    expect(put?.body).toMatchObject({ name: 'DNS de casa', slow_ms: 800, interval_s: 300 })
  })

  it('un monitor que no existe lo dice', async () => {
    stubApi({ 'GET /api/monitors/99': { status: 404, body: { error: 'No existe ese monitor' } } })
    renderForm('/monitores/99/editar')

    expect(await screen.findByRole('alert')).toHaveTextContent('No existe ese monitor')
    expect(screen.queryByRole('button', { name: 'Guardar monitor' })).not.toBeInTheDocument()
  })

  it('eliminar pide confirmar y no borra antes', async () => {
    const { calls } = stubApi({ 'GET /api/monitors/4': existing, 'DELETE /api/monitors/4': { status: 204 } })
    renderForm('/monitores/4/editar')
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: 'Eliminar' }))
    expect(screen.getByText(/¿Eliminar este monitor y todo su historial\?/)).toBeInTheDocument()
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)

    await user.click(screen.getByRole('button', { name: 'No' }))
    expect(screen.getByRole('button', { name: 'Eliminar' })).toBeInTheDocument()
    expect(calls.some((c) => c.method === 'DELETE')).toBe(false)

    await user.click(screen.getByRole('button', { name: 'Eliminar' }))
    await user.click(screen.getByRole('button', { name: 'Sí, eliminar' }))
    expect(await screen.findByText('lista de monitores')).toBeInTheDocument()
    expect(calls.filter((c) => c.method === 'DELETE')).toHaveLength(1)
  })

  it('si eliminar falla muestra el error y vuelve a pedir confirmación', async () => {
    stubApi({
      'GET /api/monitors/4': existing,
      'DELETE /api/monitors/4': { status: 500, body: { error: 'Error interno' } },
    })
    renderForm('/monitores/4/editar')
    const user = userEvent.setup()

    await user.click(await screen.findByRole('button', { name: 'Eliminar' }))
    await user.click(screen.getByRole('button', { name: 'Sí, eliminar' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Error interno')
    expect(screen.getByRole('button', { name: 'Eliminar' })).toBeInTheDocument()
  })

  it('el formulario nuevo no ofrece eliminar', () => {
    stubApi({})
    renderForm('/monitores/nuevo')
    expect(screen.queryByRole('button', { name: 'Eliminar' })).not.toBeInTheDocument()
  })
})

// formatSeconds separa el número de la unidad con un espacio de no separación.
const plain = (text: string) => text.replace(/\u00a0/g, ' ')

describe('detectionText', () => {
  it('da el rango entre (reintentos−1) y reintentos intervalos', () => {
    expect(plain(detectionText(60, 3))).toBe('con estos valores, una caída se avisa entre 2 y 3 min después de empezar')
    expect(plain(detectionText(30, 5))).toBe('con estos valores, una caída se avisa entre 120 y 150 s después de empezar')
  })

  it('con un solo reintento se avisa en el primer chequeo fallido', () => {
    expect(plain(detectionText(300, 1))).toBe('con estos valores, una caída se avisa hasta 5 min después de empezar')
  })
})
