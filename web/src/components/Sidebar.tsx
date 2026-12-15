import { useQueryClient } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { NavLink } from 'react-router-dom'
import { api } from '../api/client'
import { useHost } from '../api/host'
import { useMonitors } from '../api/monitors'
import { formatUptime } from '../lib/format'
import {
  AlertasIcon,
  BrandIcon,
  EstadoIcon,
  LogsIcon,
  MetricasIcon,
  MonitoresIcon,
  ResumenIcon,
} from './icons'
import styles from './Sidebar.module.css'

const links: { to: string; label: string; icon: ReactNode; end?: boolean }[] = [
  { to: '/', label: 'Resumen', icon: <ResumenIcon />, end: true },
  { to: '/monitores', label: 'Monitores', icon: <MonitoresIcon /> },
  { to: '/metricas', label: 'Métricas', icon: <MetricasIcon /> },
  { to: '/logs', label: 'Logs', icon: <LogsIcon /> },
  { to: '/alertas', label: 'Alertas', icon: <AlertasIcon /> },
  { to: '/estado', label: 'Página de estado', icon: <EstadoIcon /> },
]

export function Sidebar() {
  const queryClient = useQueryClient()
  const { data: monitors } = useMonitors()
  // Defensivo: mientras carga (o si la respuesta no es una lista) no se muestra insignia.
  const down = Array.isArray(monitors) ? monitors.filter((m) => m.status === 'down').length : 0

  async function logout() {
    try {
      await api('/api/auth/logout', { method: 'POST' })
    } finally {
      // Con o sin éxito, se vuelve a preguntar el estado: AuthGate decide qué mostrar.
      await queryClient.invalidateQueries({ queryKey: ['auth'] })
    }
  }

  return (
    <nav aria-label="Navegación principal" className={styles.nav}>
      <div className={styles.brand}>
        <BrandIcon />
        <span className={styles.brandName}>Custos</span>
      </div>

      <HostBlock />

      <div className={styles.links}>
        {links.map((l) => (
          <NavLink key={l.to} to={l.to} end={l.end} className={styles.link}>
            {l.icon}
            {l.label}
            {l.to === '/monitores' && down > 0 && (
              <span className={styles.badge}>
                <span aria-hidden="true" className={`${styles.dot} ${styles.dotDown}`} />
                <span className="mono">{down === 1 ? '1 caído' : `${down} caídos`}</span>
              </span>
            )}
          </NavLink>
        ))}
      </div>

      <div className={styles.card}>
        <span className={styles.cardTitle}>
          <span aria-hidden="true" className={`${styles.dot} ${styles.dotWarn}`} />
          Sin heartbeat externo
        </span>
        <span className={styles.cardText}>Si este servidor se apaga, Custos no puede avisarte</span>
        <NavLink to="/alertas" className={styles.cardLink}>
          Configurar
        </NavLink>
      </div>

      <button type="button" className={styles.logout} onClick={() => void logout()}>
        Cerrar sesión
      </button>
    </nav>
  )
}

function HostBlock() {
  const { data, isError } = useHost()

  const name = isError ? 'Sin datos' : (data?.hostname ?? '—')
  const known = data && !isError
  const meta = known
    ? [data.os, data.uptime_seconds > 0 ? `arriba ${formatUptime(data.uptime_seconds)}` : '']
        .filter(Boolean)
        .join(' · ')
    : ''

  return (
    <div className={styles.host}>
      <span className={styles.hostLabel}>Host</span>
      <span className={styles.hostRow}>
        <span aria-hidden="true" className={`${styles.dot} ${known ? '' : styles.dotMuted}`} />
        <span className={styles.hostName}>{name}</span>
      </span>
      {meta && <span className={styles.hostMeta}>{meta}</span>}
    </div>
  )
}
