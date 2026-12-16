import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { api } from './client'

/** consecutive y percent en 0 apagan su condición. */
export type Breaker = { enabled: boolean; consecutive: number; percent: number; window: number }

const PATH = '/api/alerts/breaker'

export function useBreaker() {
  return useQuery({ queryKey: ['alerts', 'breaker'], queryFn: () => api<Breaker>(PATH) })
}

export function useSaveBreaker() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: (rule: Breaker) => api<Breaker>(PATH, { method: 'PUT', body: rule }),
    onSuccess: (saved) => client.setQueryData(['alerts', 'breaker'], saved),
  })
}
