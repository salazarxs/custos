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
import { apiErrorText, t } from '../../i18n'

type Filter = 'all' | 'down' | 'warn' | 'paused'

const FILTERS: { id: Filter; label: string; match: (m: Monitor) => boolean }[] = [
  { id: 'all', label: t('monitors.filterAll'), match: () => true },
  { id: 'down', label: t('monitors.filterDown'), match: (m) => m.status === 'down' },
  { id: 'warn', label: t('monitors.filterWarn'), match: hasWarning },
  { id: 'paused', label: t('monitors.filterPaused'), match: (m) => m.paused },
]

const EVENT_COLOR: Record<string, string> = {
  down: 'var(--down)',
  up: 'var(--up)',
  slow: 'var(--warn)',
  normal: 'var(--up)',
  cert: 'var(--warn)',
  degraded: 'var(--warn)',
  stable: 'var(--up)',
}

function intervalSummary(monitors: Monitor[]): string {
  const intervals = new Set(monitors.map((m) => m.interval_s))
  if (intervals.size === 1) return t('monitors.every', { v: formatSeconds([...intervals][0]) })
  return t('monitors.mixedIntervals')
}

export function MonitorsPage() {
  const { data: monitors, isPending, isError, error } = useMonitors()
  const { id: idParam } = useParams()
  const navigate = useNavigate()
  const [filter, setFilter] = useState<Filter>('all')
  const [query, setQuery] = useState('')

  if (isPending) return <p className={styles.loading}>{t('monitors.loading')}</p>
  if (isError) {
    return (
      <p role="alert" className={shared.error}>
        {error instanceof ApiError ? apiErrorText(error) : t('monitors.loadError')}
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
          <h1 className={shared.title}>{t('nav.monitors')}</h1>
          <p className={`${shared.subtitle} mono`}>
            {monitors.length === 0
              ? t('monitors.none')
              : `${monitors.length} ${t(monitors.length === 1 ? 'monitors.probeOne' : 'monitors.probeMany')} · ${t('monitors.kinds')} · ${intervalSummary(monitors)}`}
          </p>
        </div>
        <Link to="/monitores/nuevo" className={shared.primary}>
          <PlusIcon />
          {t('monitors.new')}
        </Link>
      </header>

      {monitors.length === 0 ? (
        <div className={shared.card}>
          <p className={shared.empty}>
            {t('monitors.emptyBefore')} <Link to="/monitores/nuevo">{t('monitors.emptyLink')}</Link> {t('monitors.emptyAfter')}
          </p>
        </div>
      ) : (
        <>
          <div className={styles.toolbar}>
            <label className={styles.search}>
              <SearchIcon />
              <span className={shared.srOnly}>{t('monitors.search')}</span>
              <input type="search" placeholder={t('monitors.searchPlaceholder')} value={query} onChange={(e) => setQuery(e.target.value)} />
            </label>
            <div role="group" aria-label={t('monitors.filterLabel')} className={styles.filters}>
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
              <p className={shared.empty}>{t('monitors.noMatch')}</p>
            </div>
          ) : (
            <div className={styles.body}>
              <section aria-label={t('monitors.list')} className={styles.list}>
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
              {t('test.now')}
            </button>
            <button
              type="button"
              className={`${shared.secondary} ${shared.small}`}
              disabled={pause.isPending}
              onClick={() => pause.mutate({ id: m.id, paused: !m.paused })}
            >
              {t(m.paused ? 'monitors.resume' : 'monitors.pause')}
            </button>
            <Link to={`/monitores/${m.id}/editar`} className={`${shared.secondary} ${shared.small}`}>
              {t('monitors.edit')}
            </Link>
          </div>
        </div>

        {pause.isError && (
          <p role="alert" className={shared.error}>
            {pause.error instanceof ApiError ? apiErrorText(pause.error) : t('monitors.pauseError')}
          </p>
        )}

        {(test.isPending || test.isError || test.data) && (
          <TestPanel result={test.data} pending={test.isPending} error={test.error} />
        )}

        <dl className={styles.stats}>
          <Stat label={t('monitors.latency')} value={m.latency_ms !== null ? formatMs(m.latency_ms) : '—'} />
          <Stat label={t('monitors.avg24')} value={stats?.avg_24h_ms != null ? formatMs(stats.avg_24h_ms) : '—'} />
          <Stat label={t('monitors.uptime24')} value={stats?.uptime_24h != null ? formatPercent(stats.uptime_24h) : '—'} />
          <Stat label={t('monitors.uptime30')} value={stats?.uptime_30d != null ? formatPercent(stats.uptime_30d) : '—'} />
          <Stat
            label={t('monitors.cert')}
            value={certDays === null ? '—' : certDays < 0 ? t('monitors.certExpired') : `${certDays} d`}
            color={m.cert_warn ? 'var(--warn)' : undefined}
          />
        </dl>

        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          <div className={styles.chartHead}>
            <h3 className={shared.cardTitle}>{t('monitors.chartTitle')}</h3>
            <span className={`${styles.chartNote} mono`}>{t('monitors.chartNote')}</span>
          </div>
          {m.kind === 'docker' ? (
            <p className={styles.chartEmpty}>{t('monitors.dockerNoLatency')}</p>
          ) : latency.data && pointsWithData ? (
            <LatencyChart points={latency.data} />
          ) : (
            <p className={styles.chartEmpty}>
              {latency.isPending
                ? t('common.loading')
                : latency.isError
                  ? t('monitors.chartError')
                  : t('monitors.chartEmpty')}
            </p>
          )}
        </div>
      </div>

      <div className={styles.lower}>
        <div className={shared.card}>
          <h3 className={shared.cardTitle}>{t('monitors.config')}</h3>
          <dl className={`${styles.config}`}>
            <dt>{t('monitors.interval')}</dt>
            <dd className="mono">{formatSeconds(m.interval_s)}</dd>
            <dt>{t('monitors.retries')}</dt>
            <dd className="mono">{t('monitors.retriesValue', { n: m.retries })}</dd>
            <dt>{t('monitors.recover')}</dt>
            <dd className="mono">{t('monitors.recoverValue', { n: m.recover_after })}</dd>
            <dt>{t('monitors.timeout')}</dt>
            <dd className="mono">{formatSeconds(m.timeout_s)}</dd>
            <dt>{t('monitors.successIf')}</dt>
            <dd className="mono">{successRule(m)}</dd>
            <dt>{t('monitors.notify')}</dt>
            <dd className={shared.muted}>{t('monitors.withAlerts')}</dd>
            <dt>{t('monitors.maintenance')}</dt>
            <dd className={shared.muted}>{t('monitors.withAlerts')}</dd>
          </dl>
        </div>

        <div className={shared.card}>
          <h3 className={shared.cardTitle}>{t('monitors.events')}</h3>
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
              {t(events.isPending ? 'common.loading' : events.isError ? 'monitors.eventsError' : 'monitors.noEvents')}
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
