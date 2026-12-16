import type { ContainerMetric, HostMetrics } from '../api/metrics'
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
    recover_after: 1,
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

/** Respuesta de /api/metrics/host con una hora de muestras de 10 s. */
export function hostMetrics(over: Partial<HostMetrics> = {}): HostMetrics {
  const t = [1_800_000_000, 1_800_000_010, 1_800_000_020]
  return {
    info: { cpu_model: 'Ryzen 5 5600G', threads: 12, mem_total: 16 * 1024 ** 3, interval_s: 10, net_iface: 'eno1' },
    current: {
      at: '2026-12-15T10:00:00Z',
      cpu: 23,
      mem_used: 9.4 * 1024 ** 3,
      mem_total: 16 * 1024 ** 3,
      load1: 1.12,
      load5: 0.98,
      load15: 0.87,
      temp: 54,
      net_rx: 4.2 * 1024 ** 2,
      net_tx: 0.8 * 1024 ** 2,
      disk_read: 0,
      disk_write: 0,
    },
    stats: { cpu_avg_24h: 19, temp_max_24h: 71 },
    series: {
      step_s: 10,
      t,
      cpu: [20, 23, 25],
      mem: [1, 2, 3],
      net_rx: [1, 2, 3],
      net_tx: [1, 2, 3],
      disk_read: [0, 0, 0],
      disk_write: [0, 0, 0],
    },
    ...over,
  }
}

export function containerMetric(over: Partial<ContainerMetric> = {}): ContainerMetric {
  return {
    name: 'minecraft',
    image: 'itzg/minecraft-server',
    state: 'running',
    cpu: 18.2,
    mem: 3.1 * 1024 ** 3,
    mem_limit: 4 * 1024 ** 3,
    net_rx: 1.8 * 1024 ** 2,
    net_tx: 0.6 * 1024 ** 2,
    restarts: 0,
    restarts_recent: 0,
    ...over,
  }
}
