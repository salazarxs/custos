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
import { t } from '../i18n'
import { LangSwitch } from './LangSwitch'

const links: { to: string; label: string; icon: ReactNode; end?: boolean }[] = [
  { to: '/', label: t('nav.summary'), icon: <ResumenIcon />, end: true },
  { to: '/monitores', label: t('nav.monitors'), icon: <MonitoresIcon /> },
  { to: '/metricas', label: t('nav.metrics'), icon: <MetricasIcon /> },
  { to: '/logs', label: t('nav.logs'), icon: <LogsIcon /> },
  { to: '/alertas', label: t('nav.alerts'), icon: <AlertasIcon /> },
  { to: '/estado', label: t('nav.status'), icon: <EstadoIcon /> },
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
    <nav aria-label={t('nav.label')} className={styles.nav}>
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
                <span className="mono">{down === 1 ? t('nav.downOne') : t('nav.downMany', { n: down })}</span>
              </span>
            )}
          </NavLink>
        ))}
      </div>

      <div className={styles.card}>
        <span className={styles.cardTitle}>
          <span aria-hidden="true" className={`${styles.dot} ${styles.dotWarn}`} />
          {t('nav.noHeartbeat')}
        </span>
        <span className={styles.cardText}>{t('nav.noHeartbeatText')}</span>
        <NavLink to="/alertas" className={styles.cardLink}>
          {t('nav.configure')}
        </NavLink>
      </div>

      <button type="button" className={styles.logout} onClick={() => void logout()}>
        {t('nav.logout')}
      </button>
      <LangSwitch />
    </nav>
  )
}

function HostBlock() {
  const { data, isError } = useHost()

  const name = isError ? t('nav.noData') : (data?.hostname ?? '—')
  const known = data && !isError
  const meta = known
    ? [data.os, data.uptime_seconds > 0 ? t('nav.uptime', { v: formatUptime(data.uptime_seconds) }) : '']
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
