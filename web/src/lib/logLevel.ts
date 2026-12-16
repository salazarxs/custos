export type Level = 'ERROR' | 'WARN' | 'INFO' | 'DEBUG'
export type LevelFilter = 'all' | 'info' | 'warn' | 'error'

// Orden importa: "warn: retrying after error" cuenta como error.
const WORDS: [Level, RegExp][] = [
  ['ERROR', /\b(error|err|fatal|panic|crit|critical)\b/i],
  ['WARN', /\b(warn|warning|wrn)\b/i],
  ['DEBUG', /\b(debug|dbg|trace)\b/i],
]

function parseJson(msg: string): Record<string, unknown> | null {
  if (!msg.startsWith('{')) return null
  try {
    return JSON.parse(msg)
  } catch {
    return null
  }
}

function byWord(text: string): Level | null {
  return WORDS.find(([, re]) => re.test(text))?.[0] ?? null
}

/** El campo de nivel de un log JSON manda; si no hay, se busca una palabra conocida. */
export function detectLevel(msg: string): Level {
  const json = parseJson(msg)
  const field = json && (json.level ?? json.lvl ?? json.severity)
  // pino y bunyan usan números: 20 debug, 30 info, 40 warn, 50 error, 60 fatal.
  if (typeof field === 'number') return field >= 50 ? 'ERROR' : field >= 40 ? 'WARN' : field <= 20 ? 'DEBUG' : 'INFO'
  if (typeof field === 'string') return byWord(field) ?? 'INFO'
  return byWord(msg) ?? 'INFO'
}

export function prettyJson(msg: string): string {
  const json = parseJson(msg)
  return json ? JSON.stringify(json, null, 2) : msg
}

export function passesLevel(level: Level, filter: LevelFilter): boolean {
  if (filter === 'error') return level === 'ERROR'
  if (filter === 'warn') return level === 'ERROR' || level === 'WARN'
  if (filter === 'info') return level !== 'DEBUG'
  return true
}
