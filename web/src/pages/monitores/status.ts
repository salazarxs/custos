import type { CheckStatus, Kind, Monitor, MonitorConfig, Status } from '../../api/monitors'

export const STATUS_LABEL: Record<Status, string> = {
  up: 'arriba',
  slow: 'lento',
  pending: 'pendiente',
  down: 'caído',
  paused: 'pausado',
  unknown: 'sin datos',
}

/** Variable CSS del punto de estado. */
export const STATUS_DOT: Record<Status, string> = {
  up: 'var(--up)',
  slow: 'var(--warn)',
  pending: 'var(--warn)',
  down: 'var(--down)',
  paused: 'var(--text-muted)',
  unknown: 'var(--text-muted)',
}

/** Variable CSS del texto del estado: solo lo problemático llama la atención. */
export const STATUS_TEXT: Record<Status, string> = {
  up: 'var(--text-2)',
  slow: 'var(--warn)',
  pending: 'var(--warn)',
  down: 'var(--down-log)',
  paused: 'var(--text-muted)',
  unknown: 'var(--text-muted)',
}

export const BAR_COLOR: Record<CheckStatus, string> = {
  up: 'var(--up-bar)',
  slow: 'var(--warn)',
  down: 'var(--down)',
}

export const KIND_LABELS: Record<Kind, { label: string; hint: string }> = {
  http: { label: 'HTTP o HTTPS', hint: 'Responde una URL' },
  tcp: { label: 'TCP', hint: 'Un puerto abierto' },
  ping: { label: 'Ping', hint: 'Un host en la red' },
  dns: { label: 'DNS', hint: 'Un nombre que resuelve' },
  docker: { label: 'Contenedor', hint: 'Estado en Docker' },
}

export function kindName(m: Pick<MonitorConfig, 'kind' | 'target'>): string {
  switch (m.kind) {
    case 'http':
      return m.target.startsWith('https://') ? 'HTTPS' : 'HTTP'
    case 'tcp':
      return 'TCP'
    case 'ping':
      return 'Ping'
    case 'dns':
      return 'DNS'
    case 'docker':
      return 'Docker'
  }
}

/** Cómo se muestra el destino: el contenedor y el DNS llevan un texto más descriptivo que el valor guardado. */
export function targetText(m: Pick<MonitorConfig, 'kind' | 'target' | 'settings'>): string {
  if (m.kind === 'docker') return `contenedor ${m.target}`
  if (m.kind === 'dns') {
    const record = `${m.target} ${m.settings.record_type ?? 'A'}`
    const server = m.settings.dns_server?.replace(/:53$/, '')
    return server ? `${server} · ${record}` : record
  }
  return m.target
}

/** La condición de éxito, en la misma redacción que el mockup. */
export function successRule(m: Pick<MonitorConfig, 'kind' | 'settings'>): string {
  const s = m.settings
  switch (m.kind) {
    case 'http':
      return `HTTP ${s.accepted_codes ?? '200–299'}${s.keyword ? ` · contiene «${s.keyword}»` : ''}`
    case 'tcp':
      return 'puerto abierto'
    case 'ping':
      return 'responde ICMP'
    case 'dns':
      return s.expected ? `resuelve a ${s.expected}` : `resuelve el registro ${s.record_type ?? 'A'}`
    case 'docker':
      return 'estado running'
  }
}

/** "Con aviso": responde, pero lento o con el certificado por vencer. */
export function hasWarning(m: Monitor): boolean {
  return m.status === 'slow' || (m.cert_warn && m.status !== 'paused')
}

/** Las barras del mockup son siempre 20: si hay menos chequeos, los huecos van a la izquierda. */
export const BAR_SLOTS = 20

export function padBars(bars: CheckStatus[]): (CheckStatus | null)[] {
  const last = bars.slice(-BAR_SLOTS)
  return [...Array<null>(BAR_SLOTS - last.length).fill(null), ...last]
}
