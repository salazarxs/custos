import { Link } from 'react-router-dom'

const title = { margin: 0, fontSize: 28, fontWeight: 600 } as const
const text = { margin: 0, color: 'var(--text-2)' } as const

/** Pantalla vacía de una sección que llega en un hito posterior. */
export function Placeholder({ title: heading }: { title: string }) {
  return (
    <>
      <h1 style={title}>{heading}</h1>
      <p style={text}>Esta sección llega en un próximo hito</p>
    </>
  )
}

export function NotFound() {
  return (
    <>
      <h1 style={title}>Página no encontrada</h1>
      <p style={text}>
        <Link to="/">Volver al resumen</Link>
      </p>
    </>
  )
}
