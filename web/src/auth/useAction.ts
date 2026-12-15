import { useState, type FormEvent } from 'react'
import { ApiError } from '../api/client'

/** Error de validación del propio formulario: su mensaje (en español) se muestra tal cual. */
export class FormValidationError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'FormValidationError'
  }
}

/**
 * Envoltorio de un envío de formulario: evita el envío por defecto, marca "en curso" mientras
 * dura y convierte los fallos en el mensaje que se muestra al usuario.
 */
export function useAction(run: () => Promise<void>) {
  const [error, setError] = useState<string | null>(null)
  const [pending, setPending] = useState(false)

  async function submit(event: FormEvent) {
    event.preventDefault()
    setError(null)
    setPending(true)
    try {
      await run()
    } catch (err) {
      setError(
        err instanceof ApiError || err instanceof FormValidationError
          ? err.message
          : 'No se pudo conectar con Custos',
      )
    } finally {
      setPending(false)
    }
  }

  return { error, pending, submit }
}
