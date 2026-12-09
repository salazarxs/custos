import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../api/client'
import { AuthCard, Field, FormError, SubmitButton, formClass } from './AuthCard'
import { useAction } from './useAction'

export function LoginPage() {
  const queryClient = useQueryClient()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')

  const { error, pending, submit } = useAction(async () => {
    await api('/api/auth/login', { method: 'POST', body: { username, password } })
    await queryClient.invalidateQueries({ queryKey: ['auth'] })
  })

  return (
    <AuthCard title="Inicia sesión">
      <form className={formClass} onSubmit={submit}>
        <Field
          label="Usuario"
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
          label="Contraseña"
          name="password"
          type="password"
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        {error && <FormError>{error}</FormError>}
        <SubmitButton pending={pending}>Entrar</SubmitButton>
      </form>
    </AuthCard>
  )
}
