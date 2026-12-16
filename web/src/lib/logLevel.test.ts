import { describe, expect, it } from 'vitest'
import { detectLevel, passesLevel, prettyJson } from './logLevel'

describe('detectLevel', () => {
  it.each([
    ['{"level":"warn","msg":"hola"}', 'WARN'],
    ['{"level":"info","msg":"0 errors, no error"}', 'INFO'],
    ['{"level":50}', 'ERROR'],
    ['[Server thread/WARN]: can’t keep up', 'WARN'],
    ['connect() failed: [error] refused', 'ERROR'],
    ['DEBUG peer connected', 'DEBUG'],
    ['terror en la sala', 'INFO'],
    ['{roto', 'INFO'],
  ])('%s → %s', (msg, level) => {
    expect(detectLevel(msg)).toBe(level)
  })

  it('filtra como el mockup y solo formatea JSON válido', () => {
    expect(passesLevel('ERROR', 'warn')).toBe(true)
    expect(passesLevel('INFO', 'warn')).toBe(false)
    expect(passesLevel('DEBUG', 'info')).toBe(false)
    expect(prettyJson('{"a":1}')).toBe('{\n  "a": 1\n}')
    expect(prettyJson('{roto')).toBe('{roto')
  })
})
