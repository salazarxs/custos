// Formato numérico en español: coma decimal y un espacio de no separación (U+00A0) antes de la unidad,
// para que "99,41 %" no se parta en dos líneas.

const NBSP = ' '

/** 99.41 → "99,41"; sin ceros finales: 100 → "100". */
export function formatNumber(n: number, maxDecimals = 2): string {
  return new Intl.NumberFormat('es-ES', {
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
  return 'menos de 1 min'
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

/** "hace 4 s", "hace 6 min", "hace 3 h", "hace 2 d". */
export function formatRelative(iso: string, now: Date = new Date()): string {
  const s = Math.max(0, Math.round((now.getTime() - new Date(iso).getTime()) / 1000))
  if (s < 60) return `hace${NBSP}${s}${NBSP}s`
  if (s < 3_600) return `hace${NBSP}${Math.floor(s / 60)}${NBSP}min`
  if (s < 86_400) return `hace${NBSP}${Math.floor(s / 3_600)}${NBSP}h`
  return `hace${NBSP}${Math.floor(s / 86_400)}${NBSP}d`
}

const hhmm = new Intl.DateTimeFormat('es-ES', { hour: '2-digit', minute: '2-digit', hour12: false })

function startOfDay(d: Date): number {
  return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
}

/** Hora de un evento: "12:35" si es de hoy, "ayer 22:18" si es de ayer y "hace 30 d" si es más viejo. */
export function formatEventTime(iso: string, now: Date = new Date()): string {
  const t = new Date(iso)
  const daysAgo = Math.round((startOfDay(now) - startOfDay(t)) / 86_400_000)
  if (daysAgo <= 0) return hhmm.format(t)
  if (daysAgo === 1) return `ayer ${hhmm.format(t)}`
  return `hace${NBSP}${daysAgo}${NBSP}d`
}
