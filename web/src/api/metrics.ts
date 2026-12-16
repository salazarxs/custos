import { keepPreviousData, useQuery } from '@tanstack/react-query'
import { api } from './client'

export type RangeId = '1h' | '24h' | '7d' | '30d'

export type HostCurrent = {
  at: string
  cpu: number
  mem_used: number
  mem_total: number
  load1: number
  load5: number
  load15: number
  temp: number | null
  net_rx: number
  net_tx: number
  disk_read: number
  disk_write: number
}

/** Series por columnas: t son segundos Unix y los demás arrays van alineados con t. */
export type HostSeries = {
  step_s: number
  t: number[]
  cpu: number[]
  mem: number[]
  net_rx: number[]
  net_tx: number[]
  disk_read: number[]
  disk_write: number[]
}

export type HostMetrics = {
  info: { cpu_model: string; threads: number; mem_total: number; interval_s: number; net_iface: string }
  current: HostCurrent | null
  stats: { cpu_avg_24h: number | null; temp_max_24h: number | null }
  series: HostSeries
}

export type ContainerMetric = {
  name: string
  image: string
  state: string
  cpu: number
  mem: number
  mem_limit: number
  /** null si el contenedor usa la red del servidor o no se pudo leer. */
  net_rx: number | null
  net_tx: number | null
  restarts: number
  restarts_recent: number
}

export type ContainersResponse = { docker_error?: string; containers: ContainerMetric[] }

export type Series = { step_s: number; t: number[]; v: number[] }

export type ContainerHistory = {
  mem: Series
  cpu: Series
  mem_limit: number
  restarts_7d: number
  /** Segundos Unix del último reinicio de los 7 días, o null. */
  last_restart: number | null
}

export type Disk = { mount: string; device: string; used: number; total: number }

/** Las muestras llegan cada 10 s; los rangos largos cambian poco y pesan más. */
function refreshFor(range: RangeId): number {
  return range === '1h' ? 10_000 : 30_000
}

export function useHostMetrics(range: RangeId) {
  return useQuery({
    queryKey: ['metrics', 'host', range],
    queryFn: () => api<HostMetrics>(`/api/metrics/host?range=${range}`),
    refetchInterval: refreshFor(range),
    placeholderData: keepPreviousData, // al cambiar de rango se conserva el gráfico anterior hasta que llega el nuevo
  })
}

export function useContainerMetrics() {
  return useQuery({
    queryKey: ['metrics', 'containers'],
    queryFn: () => api<ContainersResponse>('/api/metrics/containers'),
    refetchInterval: 10_000,
  })
}

/** Historial de un contenedor (memoria 7 d y CPU 24 h). Sin nombre (null) no consulta. */
export function useContainerHistory(name: string | null) {
  return useQuery({
    queryKey: ['metrics', 'containers', name],
    queryFn: () => api<ContainerHistory>(`/api/metrics/containers/${encodeURIComponent(name!)}`),
    enabled: name !== null,
    refetchInterval: 60_000,
  })
}

export function useDisks() {
  return useQuery({
    queryKey: ['metrics', 'disks'],
    queryFn: () => api<Disk[]>('/api/metrics/disks'),
    refetchInterval: 60_000,
  })
}
