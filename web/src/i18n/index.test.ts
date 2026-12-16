import { describe, expect, it, vi } from 'vitest'
import { apiErrorText, resolveLang, t } from '.'

describe('i18n', () => {
  it('elige el idioma guardado y, si no hay, el del navegador', () => {
    expect(resolveLang('en', 'es-CL')).toBe('en')
    expect(resolveLang(null, 'es-CL')).toBe('es')
    expect(resolveLang('fr', 'de-DE')).toBe('en')
  })

  it('interpola y traduce errores por código, con el mensaje del servidor como respaldo', () => {
    expect(t('errors.too_many_attempts', { min: 3 })).toBe('Demasiados intentos. Prueba de nuevo en 3 min')
    expect(apiErrorText({ message: 'x', code: 'too_many_containers', params: { max: 64 } })).toBe('Elige entre 1 y 64 contenedores')
    expect(apiErrorText({ message: 'del servidor', code: 'nuevo' })).toBe('del servidor')
    expect(apiErrorText({ message: 'sin código' })).toBe('sin código')
  })

  it('en inglés cambia textos y formatos', async () => {
    localStorage.setItem('custos.lang', 'en')
    vi.resetModules()
    const f = await import('../lib/format')
    expect(f.formatPercent(99.41)).toBe('99.41 %')
    expect(f.formatRelative('2026-01-01T00:00:00Z', new Date('2026-01-01T00:06:00Z'))).toBe('6 min ago')
    localStorage.setItem('custos.lang', 'es')
    vi.resetModules()
  })
})
