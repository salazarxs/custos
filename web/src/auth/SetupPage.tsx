import { useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { api } from '../api/client'
import { AuthCard, Field, FormError, SubmitButton, formClass } from './AuthCard'
import { FormValidationError, useAction } from './useAction'

export function SetupPage() {
  const queryClient = useQueryClient()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [repeat, setRepeat] = useState('')

  const { error, pending, submit } = useAction(async () => {
    if (password !== repeat) throw new FormValidationError('Las contraseñas no coinciden')
    await api('/api/auth/setup', { method: 'POST', body: { username, password } })
    await queryClient.invalidateQueries({ queryKey: ['auth'] })
  })

  return (
    <AuthCard
      title="Crea tu cuenta de administrador"
      description="Custos tiene una sola cuenta. La usarás para entrar al panel."
    >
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
          autoComplete="new-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
        />
        <Field
          label="Repite la contraseña"
          name="password-repeat"
          type="password"
          autoComplete="new-password"
          required
          value={repeat}
          onChange={(e) => setRepeat(e.target.value)}
        />
        {error && <FormError>{error}</FormError>}
        <SubmitButton pending={pending}>Crear cuenta</SubmitButton>
      </form>
    </AuthCard>
  )
}
