import { describe, expect, it } from 'vitest'
import { parseFields, parseFilter } from './logFields'

describe('parseFields', () => {
  it('aplana JSON y lee logfmt; lo demás es texto', () => {
    expect(parseFields('{"status":500,"req":{"path":"/a"},"tags":["x"]}')?.fields).toEqual({ status: '500', 'req.path': '/a', tags: '["x"]' })
    expect(parseFields('level=info msg="dijo \\"hola\\"" empty=')?.fields).toEqual({ level: 'info', msg: 'dijo "hola"', empty: '' })
    expect(parseFields('retrying with timeout=5')).toBeNull()
    expect(parseFields('GET /a?x=1 200')).toBeNull()
    expect(parseFields('{roto')).toBeNull()
    expect(parseFields('')).toBeNull()
  })
})

describe('parseFilter', () => {
  const fields = { status: '500', method: 'POST', msg: 'sin red' }
  const passes = (q: string) => parseFilter(q)!('POST /a falló', fields)

  it('combina campos y texto', () => {
    expect(passes('status=500 method=post falló')).toBe(true)
    expect(passes('status!=500')).toBe(false)
    expect(passes('user!=ana')).toBe(true)
    expect(passes('status~^5')).toBe(true)
    expect(passes('user~.*')).toBe(false)
    expect(passes('msg="sin red"')).toBe(true)
    expect(passes('status=')).toBe(true)
    expect(passes('constructor=x')).toBe(false)
    expect(parseFilter('status~(')).toBeNull()
  })
})
