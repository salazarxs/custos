import type { ReactNode } from 'react'
import { AuthCard, Loading, buttonClass } from './AuthCard'
import { LoginPage } from './LoginPage'
import { SetupPage } from './SetupPage'
import { useAuthState } from './useAuthState'

/** Deja ver `children` solo con una sesión abierta; si no, muestra la configuración inicial o el login. */
export function AuthGate({ children }: { children: ReactNode }) {
  const { data, isError, refetch, isFetching } = useAuthState()

  if (isError) {
    return (
      <AuthCard title="No se pudo conectar con Custos" description="Comprueba que Custos sigue en marcha.">
        <button type="button" className={buttonClass} disabled={isFetching} onClick={() => void refetch()}>
          Reintentar
        </button>
      </AuthCard>
    )
  }
  if (!data) return <Loading />
  if (data.setup_required) return <SetupPage />
  if (!data.authenticated) return <LoginPage />
  return <>{children}</>
}
