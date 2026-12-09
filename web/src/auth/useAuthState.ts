import { useQuery } from '@tanstack/react-query'
import { api } from '../api/client'

export type AuthState = { setup_required: boolean; authenticated: boolean; username?: string }

/** Estado de acceso: si falta crear el administrador y si hay una sesión abierta. */
export function useAuthState() {
  return useQuery({
    queryKey: ['auth'],
    queryFn: () => api<AuthState>('/api/auth/state'),
  })
}
