import { describe, expect, it } from 'vitest'
import { formatNumber, formatPercent, formatUptime } from './format'

const NBSP = ' '

describe('formatNumber', () => {
  it('usa coma decimal', () => {
    expect(formatNumber(99.41, 2)).toBe('99,41')
    expect(formatNumber(9.4, 1)).toBe('9,4')
  })

  it('no deja ceros finales', () => {
    expect(formatNumber(100, 2)).toBe('100')
    expect(formatNumber(99.9, 2)).toBe('99,9')
  })

  it('redondea al máximo de decimales', () => {
    expect(formatNumber(99.456, 2)).toBe('99,46')
  })
})

describe('formatPercent', () => {
  it('pone un espacio de no separación antes del %', () => {
    expect(formatPercent(99.41)).toBe(`99,41${NBSP}%`)
    expect(formatPercent(100)).toBe(`100${NBSP}%`)
    expect(formatPercent(99.9)).toBe(`99,9${NBSP}%`)
  })

  it('respeta el máximo de decimales', () => {
    expect(formatPercent(23.456, 0)).toBe(`23${NBSP}%`)
  })
})

describe('formatUptime', () => {
  it('muestra solo la unidad mayor', () => {
    expect(formatUptime(1_987_200)).toBe(`23${NBSP}d`)
    expect(formatUptime(10_800)).toBe(`3${NBSP}h`)
    expect(formatUptime(300)).toBe(`5${NBSP}min`)
  })

  it('redondea hacia abajo', () => {
    expect(formatUptime(86_400 * 2 + 86_399)).toBe(`2${NBSP}d`)
  })

  it('menos de un minuto', () => {
    expect(formatUptime(30)).toBe('menos de 1 min')
    expect(formatUptime(0)).toBe('menos de 1 min')
  })
})
