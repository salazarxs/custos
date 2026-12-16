import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { AlertsPage } from './AlertsPage'

afterEach(() => {
  vi.unstubAllGlobals()
})

const rule = { enabled: true, consecutive: 2, percent: 25, window: 20 }

function renderPage(put: () => Response) {
  const fetch = vi.fn(async (_url: string, init?: RequestInit) => (init?.method === 'PUT' ? put() : Response.json(rule)))
  vi.stubGlobal('fetch', fetch)
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <AlertsPage />
    </QueryClientProvider>,
  )
  return fetch
}

it('carga la regla, la edita y la guarda', async () => {
  const fetch = renderPage(() => Response.json(rule))
  const percent = await screen.findByLabelText('% de fallos (0 = no usar)')
  expect(percent).toHaveValue(25)

  await userEvent.clear(percent)
  await userEvent.type(percent, '50')
  await userEvent.click(screen.getByRole('switch'))
  await userEvent.click(screen.getByRole('button', { name: 'Guardar regla' }))

  expect(await screen.findByText('Guardado')).toBeInTheDocument()
  const put = fetch.mock.calls.find(([, init]) => init?.method === 'PUT')!
  expect(put[0]).toBe('/api/alerts/breaker')
  expect(JSON.parse(put[1]!.body as string)).toEqual({ ...rule, enabled: false, percent: 50 })
})

it('muestra el error del servidor traducido', async () => {
  renderPage(() => Response.json({ error: 'x', code: 'breaker_window', params: { n: 64 } }, { status: 400 }))
  await userEvent.click(await screen.findByRole('button', { name: 'Guardar regla' }))
  expect(await screen.findByRole('alert')).toHaveTextContent('La ventana va de 5 a 64 chequeos')
})
