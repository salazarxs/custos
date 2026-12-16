import { en } from './en'
import { es } from './es'

export type Lang = 'es' | 'en'
export type Key = keyof typeof es
type Params = Record<string, string | number>

const STORAGE_KEY = 'custos.lang'

export function resolveLang(saved: string | null, browser: string): Lang {
  if (saved === 'es' || saved === 'en') return saved
  return browser.toLowerCase().startsWith('es') ? 'es' : 'en'
}

// Se resuelve una sola vez: cambiar de idioma recarga la página (ver setLang).
export const lang = resolveLang(localStorage.getItem(STORAGE_KEY), navigator.language)
export const locale = lang === 'es' ? 'es-ES' : 'en-US'
document.documentElement.lang = lang

const messages: Record<Key, string> = lang === 'es' ? es : en

export function t(key: Key, params: Params = {}): string {
  return messages[key].replace(/\{(\w+)\}/g, (all, name: string) => String(params[name] ?? all))
}

/** Recargar evita un contexto en React y rehace los Intl.*Format creados al importar los módulos. */
export function setLang(next: Lang) {
  localStorage.setItem(STORAGE_KEY, next)
  location.reload()
}

/** Texto de un error de la API: por su código; sin código conocido, el mensaje que mandó el servidor. */
export function apiErrorText(err: { message: string; code?: string; params?: Params }): string {
  const key = `errors.${err.code}`
  return key in messages ? t(key as Key, err.params) : err.message
}
