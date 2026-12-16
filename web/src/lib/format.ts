import { locale, t } from '../i18n'

// Formato numérico según el idioma (en es: coma decimal) y un espacio de no separación (U+00A0) antes de la unidad,
// para que "99,41 %" no se parta en dos líneas.

const NBSP = ' '

/** 99.41 → "99,41"; sin ceros finales: 100 → "100". */
export function formatNumber(n: number, maxDecimals = 2): string {
  return new Intl.NumberFormat(locale, {
    minimumFractionDigits: 0,
    maximumFractionDigits: maxDecimals,
  }).format(n)
}

/** 99.41 → "99,41 %"; 100 → "100 %". */
export function formatPercent(n: number, maxDecimals = 2): string {
  return `${formatNumber(n, maxDecimals)}${NBSP}%`
}

/** Solo la unidad mayor: 1 987 200 s → "23 d", 10 800 s → "3 h", 300 s → "5 min". */
export function formatUptime(seconds: number): string {
  if (seconds >= 86_400) return `${Math.floor(seconds / 86_400)}${NBSP}d`
  if (seconds >= 3_600) return `${Math.floor(seconds / 3_600)}${NBSP}h`
  if (seconds >= 60) return `${Math.floor(seconds / 60)}${NBSP}min`
  return t('time.underMinute')
}

/** Tiempo de respuesta: 38 → "38 ms", 0,4 → "<1 ms", 1 240 → "1,2 s". */
export function formatMs(ms: number): string {
  if (ms >= 1000) return `${formatNumber(ms / 1000, 1)}${NBSP}s`
  if (ms < 1) return `<1${NBSP}ms`
  return `${Math.round(ms)}${NBSP}ms`
}

/** Segundos como duración corta: 45 → "45 s", 300 → "5 min", 7 200 → "2 h". Usa la unidad más grande que sea exacta. */
export function formatSeconds(s: number): string {
  if (s >= 86_400 && s % 86_400 === 0) return `${s / 86_400}${NBSP}d`
  if (s >= 3_600 && s % 3_600 === 0) return `${s / 3_600}${NBSP}h`
  if (s >= 60 && s % 60 === 0) return `${s / 60}${NBSP}min`
  return `${s}${NBSP}s`
}

/** Días enteros que faltan para una fecha ISO (negativo si ya pasó). */
export function daysUntil(iso: string, now: Date = new Date()): number {
  return Math.floor((new Date(iso).getTime() - now.getTime()) / 86_400_000)
}

function ago(v: string): string {
  return t('time.ago', { v })
}

/** "hace 4 s", "hace 6 min", "hace 3 h", "hace 2 d". */
export function formatRelative(iso: string, now: Date = new Date()): string {
  const s = Math.max(0, Math.round((now.getTime() - new Date(iso).getTime()) / 1000))
  if (s < 60) return ago(`${s}${NBSP}s`)
  if (s < 3_600) return ago(`${Math.floor(s / 60)}${NBSP}min`)
  if (s < 86_400) return ago(`${Math.floor(s / 3_600)}${NBSP}h`)
  return ago(`${Math.floor(s / 86_400)}${NBSP}d`)
}

const hhmm = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hour12: false })

function startOfDay(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

/** Hora de un evento: "12:35" si es de hoy, "ayer 22:18" si es de ayer y "hace 30 d" si es más viejo. */
export function formatEventTime(iso: string, now: Date = new Date()): string {
  const at = new Date(iso)
  const daysAgo = Math.round((startOfDay(now) - startOfDay(at)) / 86_400_000)
  if (daysAgo <= 0) return hhmm.format(at)
  if (daysAgo === 1) return t('time.yesterday', { v: hhmm.format(at) })
  return ago(`${daysAgo}${NBSP}d`)
}

const KIB = 1024

/** Bytes en la unidad mayor: 9 400 000 000 → "8,8 GB", 859 832 320 → "820 MB". GB y TB con un decimal; el resto, entero. */
export function formatBytes(n: number): string {
  if (n >= KIB ** 4) return `${formatNumber(n / KIB ** 4, 1)}${NBSP}TB`
  if (n >= KIB ** 3) return `${formatNumber(n / KIB ** 3, 1)}${NBSP}GB`
  if (n >= KIB ** 2) return `${Math.round(n / KIB ** 2)}${NBSP}MB`
  if (n >= KIB) return `${Math.round(n / KIB)}${NBSP}kB`
  return `${Math.round(n)}${NBSP}B`
}

/** Tasa en bytes por segundo: 4 404 019 → "4,2 MB/s", 122 880 → "120 kB/s". */
export function formatRate(bps: number): string {
  if (bps >= KIB ** 2) return `${formatNumber(bps / KIB ** 2, 1)}${NBSP}MB/s`
  if (bps >= KIB) return `${Math.round(bps / KIB)}${NBSP}kB/s`
  return `${Math.round(bps)}${NBSP}B/s`
}

/** Dos tasas con una sola unidad, la de la mayor: (1 887 436, 629 145) → "1,8 / 0,6 MB/s". */
export function formatRatePair(a: number, b: number): string {
  const top = Math.max(a, b)
  const [div, unit, decimals] = top >= KIB ** 2 ? [KIB ** 2, 'MB/s', 1] : top >= KIB ? [KIB, 'kB/s', 0] : [1, 'B/s', 0]
  return `${formatNumber(a / div, decimals)} / ${formatNumber(b / div, decimals)}${NBSP}${unit}`
}

/** Usado y total con una sola unidad, la del total: "712 de 1000 GB". */
export function formatBytesPair(used: number, total: number): string {
  const [div, unit] =
    total >= KIB ** 4 ? [KIB ** 4, 'TB'] : total >= KIB ** 3 ? [KIB ** 3, 'GB'] : [KIB ** 2, 'MB']
  const decimals = unit === 'MB' ? 0 : 1
  // es-ES no agrupa los miles de cuatro cifras: 1000 queda "1000", como en el mockup.
  return t('format.ofTotal', { used: formatNumber(used / div, decimals), total: `${formatNumber(total / div, decimals)}${NBSP}${unit}` })
}

/** 54.4 → "54 °C". */
export function formatTemp(celsius: number): string {
  return `${Math.round(celsius)}${NBSP}°C`
}
