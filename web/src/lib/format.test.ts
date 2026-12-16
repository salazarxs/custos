import { describe, expect, it } from 'vitest'
import {
  daysUntil,
  formatBytes,
  formatBytesPair,
  formatEventTime,
  formatMs,
  formatNumber,
  formatPercent,
  formatRate,
  formatRatePair,
  formatRelative,
  formatSeconds,
  formatTemp,
  formatUptime,
} from './format'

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

describe('formatMs', () => {
  it('redondea a milisegundos enteros', () => {
    expect(formatMs(38.4)).toBe(`38${NBSP}ms`)
    expect(formatMs(1)).toBe(`1${NBSP}ms`)
  })

  it('no muestra 0 ms para lo que tarda menos de uno', () => {
    expect(formatMs(0.4)).toBe(`<1${NBSP}ms`)
  })

  it('pasa a segundos con coma decimal desde 1 000 ms', () => {
    expect(formatMs(1240)).toBe(`1,2${NBSP}s`)
    expect(formatMs(10_000)).toBe(`10${NBSP}s`)
  })
})

describe('formatSeconds', () => {
  it('usa la unidad mayor que sea exacta', () => {
    expect(formatSeconds(60)).toBe(`1${NBSP}min`)
    expect(formatSeconds(300)).toBe(`5${NBSP}min`)
    expect(formatSeconds(30)).toBe(`30${NBSP}s`)
    expect(formatSeconds(90)).toBe(`90${NBSP}s`)
    expect(formatSeconds(7200)).toBe(`2${NBSP}h`)
    expect(formatSeconds(86_400)).toBe(`1${NBSP}d`)
  })
})

describe('daysUntil', () => {
  const now = new Date('2026-12-15T12:00:00Z')

  it('cuenta días enteros hacia adelante', () => {
    expect(daysUntil('2026-12-27T13:00:00Z', now)).toBe(12)
    expect(daysUntil('2026-12-16T11:00:00Z', now)).toBe(0)
  })

  it('es negativo si ya venció', () => {
    expect(daysUntil('2026-12-14T00:00:00Z', now)).toBeLessThan(0)
  })
})

describe('formatRelative', () => {
  const now = new Date('2026-12-15T12:00:00Z')
  const ago = (s: number) => new Date(now.getTime() - s * 1000).toISOString()

  it('elige la unidad según la antigüedad', () => {
    expect(formatRelative(ago(4), now)).toBe(`hace${NBSP}4${NBSP}s`)
    expect(formatRelative(ago(6 * 60), now)).toBe(`hace${NBSP}6${NBSP}min`)
    expect(formatRelative(ago(3 * 3600), now)).toBe(`hace${NBSP}3${NBSP}h`)
    expect(formatRelative(ago(2 * 86_400), now)).toBe(`hace${NBSP}2${NBSP}d`)
  })

  it('no devuelve tiempos negativos si el reloj del servidor va adelantado', () => {
    expect(formatRelative(ago(-30), now)).toBe(`hace${NBSP}0${NBSP}s`)
  })
})

describe('formatEventTime', () => {
  const now = new Date(2026, 11, 15, 13, 0, 0)

  it('muestra la hora de hoy', () => {
    expect(formatEventTime(new Date(2026, 11, 15, 12, 35).toISOString(), now)).toBe('12:35')
  })

  it('marca los de ayer', () => {
    expect(formatEventTime(new Date(2026, 11, 14, 22, 18).toISOString(), now)).toBe('ayer 22:18')
  })

  it('usa días para lo anterior', () => {
    expect(formatEventTime(new Date(2026, 10, 15, 9, 0).toISOString(), now)).toBe(`hace${NBSP}30${NBSP}d`)
  })
})

describe('formatBytes', () => {
  it('usa la unidad mayor, GB con un decimal y MB entero', () => {
    expect(formatBytes(8.8 * 1024 ** 3)).toBe(`8,8${NBSP}GB`)
    expect(formatBytes(820 * 1024 ** 2)).toBe(`820${NBSP}MB`)
    expect(formatBytes(1000 * 1024 ** 3)).toBe(`1000${NBSP}GB`)
    expect(formatBytes(4 * 1024 ** 4)).toBe(`4${NBSP}TB`)
  })

  it('baja a kB y B', () => {
    expect(formatBytes(2048)).toBe(`2${NBSP}kB`)
    expect(formatBytes(12)).toBe(`12${NBSP}B`)
  })
})

describe('formatRate', () => {
  it('formatea MB/s con un decimal y kB/s entero', () => {
    expect(formatRate(4.2 * 1024 ** 2)).toBe(`4,2${NBSP}MB/s`)
    expect(formatRate(120 * 1024)).toBe(`120${NBSP}kB/s`)
    expect(formatRate(0)).toBe(`0${NBSP}B/s`)
  })
})

describe('formatRatePair', () => {
  it('comparte la unidad de la mayor', () => {
    expect(formatRatePair(1.8 * 1024 ** 2, 0.6 * 1024 ** 2)).toBe(`1,8 / 0,6${NBSP}MB/s`)
    expect(formatRatePair(120 * 1024, 40 * 1024)).toBe(`120 / 40${NBSP}kB/s`)
    expect(formatRatePair(0, 0)).toBe(`0 / 0${NBSP}B/s`)
  })
})

describe('formatTemp', () => {
  it('redondea y lleva °C', () => {
    expect(formatTemp(54.4)).toBe(`54${NBSP}°C`)
  })
})

describe('formatBytesPair', () => {
  it('usa la unidad del total para los dos', () => {
    expect(formatBytesPair(712 * 1024 ** 3, 1000 * 1024 ** 3)).toBe('712 de 1000\u00a0GB')
    expect(formatBytesPair(31 * 1024 ** 2, 512 * 1024 ** 2)).toBe('31 de 512\u00a0MB')
    expect(formatBytesPair(1.9 * 1024 ** 4, 4 * 1024 ** 4)).toBe('1,9 de 4\u00a0TB')
  })
})
