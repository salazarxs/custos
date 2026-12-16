import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { stubApi } from '../../test/fetchStub'
import { containerMetric } from '../../test/fixtures'
import { LogsPage } from './LogsPage'

// jsdom no trae EventSource.
class FakeSource {
  static CLOSED = 2
  static all: FakeSource[] = []
  readyState = 1
  closed = false
  onopen?: () => void
  onmessage?: (e: { data: string }) => void
  onerror?: () => void
  listeners: Record<string, (e: { data: string }) => void> = {}
  url: string
  constructor(url: string) {
    this.url = url
    FakeSource.all.push(this)
  }
  addEventListener(type: string, fn: (e: { data: string }) => void) {
    this.listeners[type] = fn
  }
  close() {
    this.closed = true
  }
}

beforeEach(() => {
  FakeSource.all = []
  vi.stubGlobal('EventSource', FakeSource)
  stubApi({
    'GET /api/metrics/containers': { containers: [containerMetric({ name: 'nginx' }), containerMetric({ name: 'db', state: 'exited' })] },
  })
})

afterEach(() => {
  vi.unstubAllGlobals()
})

const last = () => FakeSource.all[FakeSource.all.length - 1]

async function renderWithLines() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <LogsPage />
    </QueryClientProvider>,
  )
  await screen.findByRole('checkbox', { name: /nginx/ })
  await act(async () => {
    const source = last()
    source.onopen?.()
    source.onmessage?.({ data: JSON.stringify({ c: 'nginx', t: 2000, msg: '\u001b[31mconnect error\u001b[0m' }) })
    source.onmessage?.({ data: JSON.stringify({ c: 'db', t: 1000, msg: '{"level":"info","msg":"listo"}' }) })
    source.listeners.aviso({ data: JSON.stringify({ c: 'db', msg: 'el contenedor no existe' }) })
    await new Promise((r) => setTimeout(r, 300))
  })
}

describe('LogsPage', () => {
  it('muestra las líneas en orden, sin códigos de color y con el JSON legible', async () => {
    await renderWithLines()
    expect(last().url).toBe('/api/logs/stream?c=db&c=nginx')
    const log = screen.getByRole('log')
    expect(log.textContent!.indexOf('listo')).toBeLessThan(log.textContent!.indexOf('connect error'))
    expect(log).toHaveTextContent('connect error')
    expect(log.textContent).not.toContain('[31m')
    expect(log.textContent).toContain('"level": "info"')
    expect(screen.getByText('db: el contenedor no existe')).toBeInTheDocument()
    expect(screen.getByText('2 líneas · 2 contenedores')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'JSON legible' }))
    expect(log.textContent).toContain('{"level":"info"')
  })

  it('filtra por nivel y texto, y avisa de una expresión regular mala', async () => {
    await renderWithLines()
    await userEvent.click(screen.getByRole('button', { name: 'Error' }))
    expect(screen.getByRole('log')).not.toHaveTextContent('listo')
    await userEvent.click(screen.getByRole('button', { name: 'Todo' }))
    await userEvent.type(screen.getByRole('searchbox'), 'lis')
    expect(screen.getByText('1 líneas · 2 contenedores')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Usar expresión regular' }))
    await userEvent.type(screen.getByRole('searchbox'), '(')
    expect(screen.getByRole('alert')).toHaveTextContent('Expresión regular no válida')
  })

  it('al desmarcar un contenedor oculta sus líneas y abre otro flujo', async () => {
    await renderWithLines()
    const first = last()
    await userEvent.click(screen.getByRole('checkbox', { name: /db/ }))
    expect(first.closed).toBe(true)
    expect(last().url).toBe('/api/logs/stream?c=nginx')
    expect(screen.getByRole('log')).not.toHaveTextContent('listo')
  })

  it('en pausa la vista no cambia', async () => {
    await renderWithLines()
    await userEvent.click(screen.getByRole('button', { name: 'En vivo' }))
    await act(async () => {
      last().onmessage?.({ data: JSON.stringify({ c: 'nginx', t: 3000, msg: 'nueva' }) })
      await new Promise((r) => setTimeout(r, 300))
    })
    expect(screen.getByRole('log')).not.toHaveTextContent('nueva')
    await userEvent.click(screen.getByRole('button', { name: 'En pausa' }))
    expect(screen.getByRole('log')).toHaveTextContent('nueva')
  })
})
