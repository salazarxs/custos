import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../api/client'
import { AuthCard, Field, FormError, SubmitButton, formClass } from './AuthCard'
import { FormValidationError, useAction } from './useAction'
import { t } from '../i18n'

export function SetupPage() {
  const queryClient = useQueryClient()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')

  const { error, pending, submit } = useAction(async () => {
    if (password !== repeat) throw new FormValidationError(t('auth.mismatch'))
    await api('/api/auth/setup', { method: 'POST', body: { username, password } })
    await queryClient.invalidateQueries({ queryKey: ['auth'] })
  })

  return (
    <AuthCard
      title={t('auth.setupTitle')}
      description={t('auth.setupDescription')}
    >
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
          autoComplete="new-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <Field
          label={t('auth.repeatPassword')}
          name="password-repeat"
          type="password"
          autoComplete="new-password"
          required
          value={repeat}
          onChange={(e) => setRepeat(e.target.value)}
        />
        {error && <FormError>{error}</FormError>}
        <SubmitButton pending={pending}>{t('auth.createAccount')}</SubmitButton>
      </form>
    </AuthCard>
  )
}
