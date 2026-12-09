import { QueryCache, QueryClient } from '@tanstack/react-query'
import { ApiError } from './client'

/**
 * Cliente de consultas de la app. Si cualquier consulta recibe un 401 (la sesión venció o se cerró
 * desde otro lado) se vuelve a consultar el estado de autenticación, y AuthGate muestra el login.
 */
export function createQueryClient(defaults: { retry?: number | boolean } = {}): QueryClient {
  const client: QueryClient = new QueryClient({
    queryCache: new QueryCache({
      onError: (error) => {
        if (error instanceof ApiError && error.status === 401) {
          void client.invalidateQueries({ queryKey: ['auth'] })
        }
      },
    }),
    defaultOptions: { queries: { retry: defaults.retry ?? 1, refetchOnWindowFocus: false } },
  })
  return client
}
