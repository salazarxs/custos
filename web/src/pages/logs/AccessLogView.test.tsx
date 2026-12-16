import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { stubApi } from '../../test/fetchStub'
import { LogsPage } from './LogsPage'

class FakeSource {
  static last: FakeSource
  static CLOSED = 2
  readyState = 1
  onopen?: () => void
  onmessage?: (e: { data: string }) => void
  url: string
  constructor(url: string) {
    this.url = url
    FakeSource.last = this
  }
  addEventListener() {}
  close() {}
}

afterEach(() => vi.unstubAllGlobals())

it('sigue servicios y archivos, filtra por campo y origen y cambia de formato', async () => {
  vi.stubGlobal('EventSource', FakeSource)
  stubApi({
    'GET /api/metrics/containers': { containers: [] },
    'GET /api/logs/sources': { units: ['nginx.service'], files: ['/var/log/app.log'] },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <LogsPage />
    </QueryClientProvider>,
  )
  await userEvent.click(screen.getByRole('button', { name: 'Access log' }))
  await userEvent.click(await screen.findByRole('checkbox', { name: 'nginx.service' }))
  await userEvent.click(screen.getByRole('checkbox', { name: '/var/log/app.log' }))
  expect(FakeSource.last.url).toBe('/api/logs/stream?f=%2Fvar%2Flog%2Fapp.log&u=nginx.service')

  await act(async () => {
    FakeSource.last.onopen?.()
    FakeSource.last.onmessage?.({ data: JSON.stringify({ k: 'u', c: 'nginx.service', t: 1000, msg: '{"status":500,"path":"/roto"}' }) })
    FakeSource.last.onmessage?.({ data: JSON.stringify({ k: 'f', c: '/var/log/app.log', t: 2000, msg: 'status=200 path=/bien' }) })
    await new Promise((r) => setTimeout(r, 300))
  })
  const log = screen.getByRole('log')
  expect(log.textContent).toContain('"status": 500')
  expect(log.textContent).toContain('"path": "/bien"')

  await userEvent.click(screen.getByRole('button', { name: 'Texto' }))
  expect(log.textContent).toContain('status=200 path=/bien')

  await userEvent.type(screen.getByRole('combobox'), 'status=500')
  expect(log.textContent).toContain('/roto')
  expect(log.textContent).not.toContain('/bien')

  await userEvent.clear(screen.getByRole('combobox'))
  await userEvent.click(screen.getByRole('button', { name: 'Servidor' }))
  expect(log.textContent).not.toContain('/roto')
  expect(screen.getByText('1 líneas · 2 orígenes')).toBeInTheDocument()
})
