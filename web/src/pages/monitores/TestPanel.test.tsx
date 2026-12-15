import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../../api/client'
import { TestPanel } from './TestPanel'

describe('TestPanel', () => {
  it('no muestra nada antes de la primera prueba', () => {
    const { container } = render(<TestPanel pending={false} error={null} />)
    expect(container).toBeEmptyDOMElement()
  })

  it('indica que está probando', () => {
    render(<TestPanel pending error={null} />)
    expect(screen.getByText('Probando…')).toBeInTheDocument()
  })

  it('muestra el mensaje en español del servidor', () => {
    render(<TestPanel pending={false} error={new ApiError(429, 'Hay demasiadas pruebas en curso')} />)
    expect(screen.getByRole('alert')).toHaveTextContent('Hay demasiadas pruebas en curso')
  })

  it('no filtra el texto de un error que no viene del servidor', () => {
    render(<TestPanel pending={false} error={new TypeError('x is undefined')} />)
    expect(screen.getByRole('alert')).toHaveTextContent('No se pudo hacer la prueba')
  })

  it('sin latencia (Docker) el veredicto no lleva tiempo', () => {
    render(
      <TestPanel
        pending={false}
        error={null}
        result={{ ok: true, latency_ms: 0, message: 'running · healthy', phases: [{ label: 'Socket', start_ms: 0, ms: 1 }] }}
      />,
    )
    expect(screen.getByText('running · healthy')).toBeInTheDocument()
  })

  it('dibuja una fila por fase, sin dividir por cero con fases de 0 ms', () => {
    render(
      <TestPanel
        pending={false}
        error={null}
        result={{
          ok: true,
          latency_ms: 0,
          message: 'Puerto abierto',
          phases: [
            { label: 'DNS', start_ms: 0, ms: 0 },
            { label: 'Conexión', start_ms: 0, ms: 0 },
          ],
        }}
      />,
    )
    expect(screen.getByText('DNS')).toBeInTheDocument()
    expect(screen.getByText('Conexión')).toBeInTheDocument()
    expect(document.body.innerHTML).not.toContain('NaN')
  })
})
