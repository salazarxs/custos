import type { Monitor } from '../api/monitors'

let next = 1

/** Un monitor HTTP sano; cada test cambia lo que le interesa. */
export function monitor(over: Partial<Monitor> = {}): Monitor {
  const id = over.id ?? next++
  return {
    id,
    name: `Monitor ${id}`,
    kind: 'http',
    target: `https://svc${id}.casa.lan`,
    settings: { method: 'GET', accepted_codes: '200–299', cert_warn_days: 14 },
    interval_s: 60,
    timeout_s: 10,
    retries: 3,
    slow_ms: 500,
    paused: false,
    status: 'up',
    status_since: '2026-12-15T10:00:00Z',
    last_check_at: new Date().toISOString(),
    latency_ms: 38,
    message: 'HTTP 200',
    cert_expires: null,
    cert_warn: false,
    bars: ['up', 'up', 'up'],
    ...over,
  }
}
