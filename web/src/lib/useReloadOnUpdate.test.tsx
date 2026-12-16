import { act, render } from '@testing-library/react'
import { MemoryRouter, useNavigate } from 'react-router-dom'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useReloadOnUpdate } from './useReloadOnUpdate'

const reload = vi.fn()
let navigate: ReturnType<typeof useNavigate>

function Probe() {
  useReloadOnUpdate()
  navigate = useNavigate()
  return null
}

async function tick(served: string, visibility: DocumentVisibilityState) {
  vi.stubGlobal('fetch', vi.fn(async () => new Response(`<script type="module" src="${served}"></script>`)))
  vi.spyOn(document, 'visibilityState', 'get').mockReturnValue(visibility)
  await act(() => vi.advanceTimersByTimeAsync(60_000))
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('location', { ...window.location, reload })
  const script = document.createElement('script')
  script.type = 'module'
  script.setAttribute('src', '/assets/index-a.js')
  document.head.append(script)
  render(
    <MemoryRouter>
      <Probe />
    </MemoryRouter>,
  )
})

afterEach(() => {
  document.head.innerHTML = ''
  reload.mockReset()
  vi.useRealTimers()
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('useReloadOnUpdate', () => {
  it('no recarga si la versión es la misma', async () => {
    await tick('/assets/index-a.js', 'hidden')
    act(() => navigate('/logs'))
    expect(reload).not.toHaveBeenCalled()
  })

  it('recarga enseguida con la pestaña oculta', async () => {
    await tick('/assets/index-b.js', 'hidden')
    expect(reload).toHaveBeenCalled()
  })

  it('con la pestaña a la vista espera a que cambie de sección', async () => {
    await tick('/assets/index-b.js', 'visible')
    expect(reload).not.toHaveBeenCalled()
    act(() => navigate('/logs'))
    expect(reload).toHaveBeenCalled()
  })
})
