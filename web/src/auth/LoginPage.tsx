import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../api/client'
import { AuthCard, Field, FormError, SubmitButton, formClass } from './AuthCard'
import { useAction } from './useAction'
import { t } from '../i18n'

export function LoginPage() {
  const queryClient = useQueryClient()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')

  const { error, pending, submit } = useAction(async () => {
    await api('/api/auth/login', { method: 'POST', body: { username, password } })
    await queryClient.invalidateQueries({ queryKey: ['auth'] })
  })

  return (
    <AuthCard title={t('auth.loginTitle')}>
      <form className={formClass} onSubmit={submit}>
        <Field
          label={t('auth.username')}
          name="username"
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          autoFocus
          required
          value={username}
          onChange={(e) => setUsername(e.target.value)}
        />
        <Field
          label={t('auth.password')}
          name="password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        {error && <FormError>{error}</FormError>}
        <SubmitButton pending={pending}>{t('auth.enter')}</SubmitButton>
      </form>
    </AuthCard>
  )
}
