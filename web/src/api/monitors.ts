import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client'

export type Kind = 'http' | 'tcp' | 'ping' | 'dns' | 'docker' | 'grpc'

/** unknown = todavía sin chequeos; paused lo calcula el servidor a partir de `paused`. */
export type Status = 'up' | 'slow' | 'pending' | 'degraded' | 'down' | 'paused' | 'unknown'

export type CheckStatus = 'up' | 'slow' | 'down'

export type Settings = {
  method?: string
  accepted_codes?: string
  keyword?: string
  follow_redirects?: boolean
  ignore_tls?: boolean
  cert_warn_days?: number
  dns_server?: string
  record_type?: string
  expected?: string
  grpc_service?: string
  grpc_tls?: boolean
}

/** Lo que se envía al crear, editar o probar un monitor. */
export type MonitorConfig = {
  name: string
  kind: Kind
  target: string
  settings: Settings
  interval_s: number
  timeout_s: number
  retries: number
  recover_after: number
  slow_ms: number
}

export type Stats = {
  avg_24h_ms: number | null
  uptime_24h: number | null
  uptime_30d: number | null
}

export type Monitor = MonitorConfig & {
  id: number
  paused: boolean
  status: Status
  status_since: string | null
  last_check_at: string | null
  latency_ms: number | null
  message: string
  cert_expires: string | null
  cert_warn: boolean
  bars: CheckStatus[]
  stats?: Stats
}

export type LatencyPoint = { t: string; ms: number | null; down: boolean }

export type MonitorEvent = { id: number; monitor_id: number; ts: string; kind: string; message: string }

export type Phase = { label: string; start_ms: number; ms: number }

export type TestResult = {
  ok: boolean
  latency_ms: number
  message: string
  meta?: string
  phases: Phase[]
  raw?: string
}

const REFRESH_MS = 10_000

/** Todos los monitores; se refrescan cada 10 s para que las barras y los estados sigan al servidor. */
export function useMonitors() {
  return useQuery({
    queryKey: ['monitors'],
    queryFn: () => api<Monitor[]>('/api/monitors'),
    refetchInterval: REFRESH_MS,
  })
}

/** Un monitor con sus estadísticas. Sin id (null) no consulta. */
export function useMonitor(id: number | null) {
  return useQuery({
    queryKey: ['monitors', id],
    queryFn: () => api<Monitor>(`/api/monitors/${id}`),
    enabled: id !== null,
    refetchInterval: REFRESH_MS,
  })
}

export function useLatency(id: number | null) {
  return useQuery({
    queryKey: ['monitors', id, 'latency'],
    queryFn: () => api<LatencyPoint[]>(`/api/monitors/${id}/latency`),
    enabled: id !== null,
    refetchInterval: 60_000,
  })
}

export function useEvents(id: number | null) {
  return useQuery({
    queryKey: ['monitors', id, 'events'],
    queryFn: () => api<MonitorEvent[]>(`/api/monitors/${id}/events?limit=20`),
    enabled: id !== null,
    refetchInterval: REFRESH_MS,
  })
}

/** Nombres de contenedor para sugerir en el formulario. Si Docker no está, llega una lista vacía. */
export function useContainers(enabled: boolean) {
  return useQuery({
    queryKey: ['docker', 'containers'],
    queryFn: () => api<string[]>('/api/docker/containers'),
    enabled,
    staleTime: 30_000,
  })
}

function useInvalidate() {
  const client = useQueryClient()
  return () => client.invalidateQueries({ queryKey: ['monitors'] })
}

export function useCreateMonitor() {
  const invalidate = useInvalidate()
  return useMutation({
    mutationFn: (config: MonitorConfig) => api<Monitor>('/api/monitors', { method: 'POST', body: config }),
    onSuccess: invalidate,
  })
}

export function useUpdateMonitor(id: number) {
  const invalidate = useInvalidate()
  return useMutation({
    mutationFn: (config: MonitorConfig) => api<Monitor>(`/api/monitors/${id}`, { method: 'PUT', body: config }),
    onSuccess: invalidate,
  })
}

export function useDeleteMonitor() {
  const invalidate = useInvalidate()
  return useMutation({
    mutationFn: (id: number) => api<void>(`/api/monitors/${id}`, { method: 'DELETE' }),
    onSuccess: invalidate,
  })
}

export function usePauseMonitor() {
  const invalidate = useInvalidate()
  return useMutation({
    mutationFn: ({ id, paused }: { id: number; paused: boolean }) =>
      api<Monitor>(`/api/monitors/${id}/${paused ? 'pause' : 'resume'}`, { method: 'POST' }),
    onSuccess: invalidate,
  })
}

/** "Probar ahora" de un monitor guardado (id) o de un borrador del formulario (config). No se guarda nada. */
export function useTestMonitor() {
  return useMutation({
    mutationFn: (target: { id: number } | { config: MonitorConfig }) =>
      'id' in target
        ? api<TestResult>(`/api/monitors/${target.id}/test`, { method: 'POST' })
        : api<TestResult>('/api/monitors/test', { method: 'POST', body: target.config }),
  })
}
