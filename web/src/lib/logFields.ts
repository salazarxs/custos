export type Fields = Record<string, string>
export type Parsed = { fields: Fields; value: unknown }

const PAIR = /\s*([^\s="]+)=("(?:[^"\\]|\\.)*"|[^\s"]*)(?=\s|$)/y

function flatten(value: object, prefix: string, out: Fields) {
  for (const [key, v] of Object.entries(value)) {
    if (v && typeof v === 'object' && !Array.isArray(v)) flatten(v, `${prefix}${key}.`, out)
    else out[prefix + key] = typeof v === 'string' ? v : JSON.stringify(v)
  }
}

/** logfmt solo si toda la línea son pares clave=valor; una frase con un "=" suelto sigue siendo texto. */
function logfmt(msg: string): Fields | null {
  const text = msg.trimEnd()
  const fields: Fields = {}
  PAIR.lastIndex = 0
  let end = 0
  for (let m = PAIR.exec(text); m; m = PAIR.exec(text)) {
    const [, key, raw] = m
    fields[key] = raw.startsWith('"') ? raw.slice(1, -1).replace(/\\(.)/g, '$1') : raw
    end = PAIR.lastIndex
  }
  return end > 0 && end === text.length ? fields : null
}

/** Campos de una línea JSON (rutas a.b) o logfmt; null si es texto plano. */
export function parseFields(msg: string): Parsed | null {
  if (msg.startsWith('{')) {
    try {
      const value = JSON.parse(msg) as object
      const fields: Fields = {}
      flatten(value, '', fields)
      return { fields, value }
    } catch {
      return null
    }
  }
  const fields = logfmt(msg)
  return fields && { fields, value: fields }
}

export type Match = (msg: string, fields: Fields | undefined) => boolean

/**
 * Términos separados por espacios, todos obligatorios: campo=valor, campo!=valor, campo~regex o un texto suelto.
 * Devuelve null si una expresión regular no es válida.
 */
export function parseFilter(text: string): Match | null {
  const terms: Match[] = []
  for (const token of text.match(/(?:[^\s"]|"[^"]*"?)+/g) ?? []) {
    const field = /^([\w.@-]+)(!=|=|~)(.*)$/.exec(token)
    if (!field) {
      const needle = token.replace(/"/g, '').toLowerCase()
      terms.push((msg) => msg.toLowerCase().includes(needle))
      continue
    }
    const [, key, op, rest] = field
    const want = rest.replace(/"/g, '')
    // A medio escribir ("status=") no se filtra todavía.
    if (!want) continue
    const get = (fields: Fields | undefined) => (fields && Object.hasOwn(fields, key) ? fields[key] : undefined)
    if (op === '~') {
      let re: RegExp
      try {
        re = new RegExp(want, 'i')
      } catch {
        return null
      }
      terms.push((_, fields) => re.test(get(fields) ?? '') && get(fields) !== undefined)
    } else {
      const lower = want.toLowerCase()
      terms.push((_, fields) => (get(fields)?.toLowerCase() === lower) === (op === '='))
    }
  }
  return (msg, fields) => terms.every((term) => term(msg, fields))
}
