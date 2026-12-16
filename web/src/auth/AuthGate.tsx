import type { ReactNode } from 'react'
import { AuthCard, Loading, buttonClass } from './AuthCard'
import { LoginPage } from './LoginPage'
import { SetupPage } from './SetupPage'
import { useAuthState } from './useAuthState'
import { t } from '../i18n'

/** Deja ver `children` solo con una sesión abierta; si no, muestra la configuración inicial o el login. */
export function AuthGate({ children }: { children: ReactNode }) {
  const { data, isError, refetch, isFetching } = useAuthState()

  if (isError) {
    return (
      <AuthCard title={t('errors.network')} description={t('auth.unreachableHint')}>
        <button type="button" className={buttonClass} disabled={isFetching} onClick={() => void refetch()}>
          {t('auth.retry')}
        </button>
      </AuthCard>
    )
  }
  if (!data) return <Loading />
  if (data.setup_required) return <SetupPage />
  if (!data.authenticated) return <LoginPage />
  return <>{children}</>
}
