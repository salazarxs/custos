import { useQuery } from '@tanstack/react-query'
import { api } from './client'

export type HostInfo = { hostname: string; os: string; uptime_seconds: number }

/** Datos del servidor para la barra lateral; se refrescan cada minuto. */
export function useHost() {
  return useQuery({
    queryKey: ['host'],
    queryFn: () => api<HostInfo>('/api/host'),
    refetchInterval: 60_000,
  })
}
