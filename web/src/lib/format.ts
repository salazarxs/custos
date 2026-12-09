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
