import { useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ApiError } from '../../api/client'
import {
  useEvents,
  useLatency,
  useMonitor,
  useMonitors,
  usePauseMonitor,
  useTestMonitor,
  type Monitor,
} from '../../api/monitors'
import { LatencyChart } from '../../components/LatencyChart'
import { PlusIcon, SearchIcon } from '../../components/icons'
import {
  daysUntil,
  formatEventTime,
  formatMs,
  formatPercent,
  formatSeconds,
} from '../../lib/format'
import { TestPanel } from './TestPanel'
import {
  BAR_COLOR,
  STATUS_DOT,
  STATUS_LABEL,
  STATUS_TEXT,
  hasWarning,
  kindName,
  padBars,
  successRule,
  targetText,
} from './status'
import shared from './shared.module.css'
import styles from './MonitorsPage.module.css'

type Filter = 'all' | 'down' | 'warn' | 'paused'

const FILTERS: { id: Filter; label: string; match: (m: Monitor) => boolean }[] = [
  { id: 'all', label: 'Todos', match: () => true },
  { id: 'down', label: 'Caídos', match: (m) => m.status === 'down' },
  { id: 'warn', label: 'Con aviso', match: hasWarning },
  { id: 'paused', label: 'Pausados', match: (m) => m.paused },
]

const EVENT_COLOR: Record<string, string> = {
  down: 'var(--down)',
  up: 'var(--up)',
  slow: 'var(--warn)',
  normal: 'var(--up)',
  cert: 'var(--warn)',
}

function intervalSummary(monitors: Monitor[]): string {
  const intervals = new Set(monitors.map((m) => m.interval_s))
  if (intervals.size === 1) return `cada ${formatSeconds([...intervals][0])}`
  return 'con intervalos distintos'
}

export function MonitorsPage() {
  const { data: monitors, isPending, isError, error } = useMonitors()
  const { id: idParam } = useParams()
  const navigate = useNavigate()
  const [filter, setFilter] = useState<Filter>('all')
  const [query, setQuery] = useState('')

  if (isPending) return <p className={styles.loading}>Cargando monitores…</p>
  if (isError) {
    return (
      <p role="alert" className={shared.error}>
        {error instanceof ApiError ? error.message : 'No se pudieron cargar los monitores'}
      </p>
    )
  }

  const needle = query.trim().toLowerCase()
  const active = FILTERS.find((f) => f.id === filter)!
  const visible = monitors.filter(
    (m) =>
      active.match(m) &&
      (needle === '' || `${m.name} ${m.target} ${kindName(m)}`.toLowerCase().includes(needle)),
  )
  // Sin id en la URL (o con uno que ya no existe) se muestra el primero de la lista visible.
  const selected = visible.find((m) => String(m.id) === idParam) ?? visible[0]

  return (
    <>
      <header className={styles.header}>
        <div className={styles.headerText}>
          <h1 className={shared.title}>Monitores</h1>
          <p className={`${shared.subtitle} mono`}>
            {monitors.length === 0
              ? 'Ninguna sonda todavía'
              : `${monitors.length} ${monitors.length === 1 ? 'sonda' : 'sondas'} · HTTP, TCP, ping, DNS y contenedores · ${intervalSummary(monitors)}`}
          </p>
        </div>
        <Link to="/monitores/nuevo" className={shared.primary}>
          <PlusIcon />
          Nuevo monitor
        </Link>
      </header>

      {monitors.length === 0 ? (
        <div className={shared.card}>
          <p className={shared.empty}>
            Todavía no hay monitores. <Link to="/monitores/nuevo">Crea el primero</Link> para vigilar un servicio.
          </p>
        </div>
      ) : (
        <>
          <div className={styles.toolbar}>
            <label className={styles.search}>
              <SearchIcon />
              <span className={shared.srOnly}>Buscar monitor</span>
              <input type="search" placeholder="Buscar" value={query} onChange={(e) => setQuery(e.target.value)} />
            </label>
            <div role="group" aria-label="Filtrar por estado" className={styles.filters}>
              {FILTERS.map((f) => (
                <button
                  key={f.id}
                  type="button"
                  className={styles.filter}
                  aria-pressed={filter === f.id}
                  onClick={() => setFilter(f.id)}
                >
                  {f.label} <span className={`${styles.count} mono`}>{monitors.filter(f.match).length}</span>
                </button>
              ))}
            </div>
          </div>

          {visible.length === 0 ? (
            <div className={shared.card}>
              <p className={shared.empty}>Ningún monitor coincide con el filtro.</p>
            </div>
          ) : (
            <div className={styles.body}>
              <section aria-label="Lista de monitores" className={styles.list}>
                {visible.map((m) => (
                  <MonitorRow
                    key={m.id}
                    monitor={m}
                    selected={m.id === selected?.id}
                    onPick={() => navigate(`/monitores/${m.id}`)}
                  />
                ))}
              </section>
              {selected && <MonitorDetail key={selected.id} summary={selected} />}
            </div>
          )}
        </>
      )}
    </>
  )
}

function MonitorRow({ monitor: m, selected, onPick }: { monitor: Monitor; selected: boolean; onPick: () => void }) {
  return (
    <button type="button" className={styles.row} aria-pressed={selected} onClick={onPick}>
      <span aria-hidden="true" className={shared.dot} style={{ background: STATUS_DOT[m.status] }} />
      <span className={styles.rowText}>
        <span className={styles.rowName}>{m.name}</span>
        <span className={`${styles.rowTarget} mono`}>
          {kindName(m)} · {targetText(m)}
        </span>
      </span>
      <span aria-hidden="true" className={styles.bars}>
        {padBars(m.bars).map((b, i) => (
          <span
            key={i}
            className={`${styles.bar} ${b === null ? styles.barEmpty : ''}`}
            style={b === null ? undefined : { background: BAR_COLOR[b] }}
          />
        ))}
      </span>
      <span className={`${styles.rowState} mono`} style={{ color: STATUS_TEXT[m.status] }}>
        {STATUS_LABEL[m.status]}
      </span>
    </button>
  )
}

function MonitorDetail({ summary }: { summary: Monitor }) {
  // La lista ya trae el estado; el detalle añade las estadísticas.
  const { data } = useMonitor(summary.id)
  const m = data ?? summary
  const stats = data?.stats

  const latency = useLatency(summary.id)
  const events = useEvents(summary.id)
  const test = useTestMonitor()
  const pause = usePauseMonitor()

  const pointsWithData = latency.data?.some((p) => p.ms !== null) ?? false
  const certDays = m.cert_expires ? daysUntil(m.cert_expires) : null

  return (
    <section aria-labelledby="detalle" className={styles.detail}>
      <div className={shared.card} style={{ gap: 24 }}>
        <div className={styles.detailHead}>
          <div className={styles.detailTitle}>
            <div className={styles.nameRow}>
              <h2 id="detalle" className={styles.name}>
                {m.name}
              </h2>
              <span className={styles.state}>
                <span aria-hidden="true" className={shared.dot} style={{ background: STATUS_DOT[m.status] }} />
                <span className="mono" style={{ color: STATUS_TEXT[m.status] }}>
                  {STATUS_LABEL[m.status]}
                </span>
              </span>
            </div>
            <span className={`${styles.target} mono`}>
              {kindName(m)} · {targetText(m)}
            </span>
          </div>
          <div className={styles.actions}>
            <button
              type="button"
              className={`${shared.secondary} ${shared.small}`}
              disabled={test.isPending}
              onClick={() => test.mutate({ id: m.id })}
            >
              Probar ahora
            </button>
            <button
              type="button"
              className={`${shared.secondary} ${shared.small}`}
              disabled={pause.isPending}
              onClick={() => pause.mutate({ id: m.id, paused: !m.paused })}
            >
              {m.paused ? 'Reanudar' : 'Pausar'}
            </button>
            <Link to={`/monitores/${m.id}/editar`} className={`${shared.secondary} ${shared.small}`}>
              Editar
            </Link>
          </div>
        </div>

        {pause.isError && (
          <p role="alert" className={shared.error}>
            {pause.error instanceof ApiError ? pause.error.message : 'No se pudo cambiar el estado del monitor'}
          </p>
        )}

        {(test.isPending || test.isError || test.data) && (
          <TestPanel result={test.data} pending={test.isPending} error={test.error} />
        )}

        <dl className={styles.stats}>
          <Stat label="Respuesta" value={m.latency_ms !== null ? formatMs(m.latency_ms) : '—'} />
          <Stat label="Promedio 24 h" value={stats?.avg_24h_ms != null ? formatMs(stats.avg_24h_ms) : '—'} />
          <Stat label="Uptime 24 h" value={stats?.uptime_24h != null ? formatPercent(stats.uptime_24h) : '—'} />
          <Stat label="Uptime 30 d" value={stats?.uptime_30d != null ? formatPercent(stats.uptime_30d) : '—'} />
          <Stat
            label="Certificado"
            value={certDays === null ? '—' : certDays < 0 ? 'vencido' : `${certDays} d`}
            color={m.cert_warn ? 'var(--warn)' : undefined}
          />
        </dl>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div className={styles.chartHead}>
            <h3 className={shared.cardTitle}>Tiempo de respuesta</h3>
            <span className={`${styles.chartNote} mono`}>últimas 24 h · 1 punto cada 15 min</span>
          </div>
          {m.kind === 'docker' ? (
            <p className={styles.chartEmpty}>Un contenedor no mide tiempo de respuesta: solo su estado.</p>
          ) : latency.data && pointsWithData ? (
            <LatencyChart points={latency.data} />
          ) : (
            <p className={styles.chartEmpty}>
              {latency.isPending
                ? 'Cargando…'
                : latency.isError
                  ? 'No se pudo cargar el gráfico.'
                  : 'Todavía no hay mediciones en las últimas 24 h.'}
            </p>
          )}
        </div>
      </div>

      <div className={styles.lower}>
        <div className={shared.card}>
          <h3 className={shared.cardTitle}>Configuración</h3>
          <dl className={`${styles.config}`}>
            <dt>Intervalo</dt>
            <dd className="mono">{formatSeconds(m.interval_s)}</dd>
            <dt>Reintentos</dt>
            <dd className="mono">{m.retries} antes de avisar</dd>
            <dt>Timeout</dt>
            <dd className="mono">{formatSeconds(m.timeout_s)}</dd>
            <dt>Éxito si</dt>
            <dd className="mono">{successRule(m)}</dd>
            <dt>Avisar a</dt>
            <dd className={shared.muted}>Llega con las alertas</dd>
            <dt>Mantenimiento</dt>
            <dd className={shared.muted}>Llega con las alertas</dd>
          </dl>
        </div>

        <div className={shared.card}>
          <h3 className={shared.cardTitle}>Eventos</h3>
          {events.data && events.data.length > 0 ? (
            <div className={styles.events}>
              {events.data.map((e) => (
                <div key={e.id} className={styles.event}>
                  <span className={`${styles.eventTime} mono`}>{formatEventTime(e.ts)}</span>
                  <span
                    aria-hidden="true"
                    className={`${shared.dot} ${styles.eventDot}`}
                    style={{ background: EVENT_COLOR[e.kind] ?? 'var(--text-muted)' }}
                  />
                  <span>{e.message}</span>
                </div>
              ))}
            </div>
          ) : (
            <p className={shared.subtitle}>
              {events.isPending ? 'Cargando…' : events.isError ? 'No se pudieron cargar los eventos.' : 'Sin eventos todavía.'}
            </p>
          )}
        </div>
      </div>
    </section>
  )
}

function Stat({ label, value, color }: { label: string; value: string; color?: string }) {
  return (
    <div className={styles.stat}>
      <dt>{label}</dt>
      <dd className="mono" style={color ? { color } : undefined}>
        {value}
      </dd>
    </div>
  )
}
