import { useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { ApiError } from '../../api/client'
import { useHost } from '../../api/host'
import {
  useContainerHistory,
  useContainerMetrics,
  useDisks,
  useHostMetrics,
  type ContainerHistory,
  type ContainerMetric,
  type Disk,
  type HostMetrics,
  type RangeId,
} from '../../api/metrics'
import { MetricChart } from '../../components/MetricChart'
import type { ChartSeries } from '../../lib/chartData'
import {
  formatBytes,
  formatBytesPair,
  formatNumber,
  formatPercent,
  formatRate,
  formatRatePair,
  formatRelative,
  formatTemp,
} from '../../lib/format'
import shared from '../monitores/shared.module.css'
import styles from './MetricsPage.module.css'
import { apiErrorText, t } from '../../i18n'

const RANGES: { id: RangeId; label: string; phrase: string }[] = [
  { id: '1h', label: '1 h', phrase: t('metrics.lastHour') },
  { id: '24h', label: '24 h', phrase: t('metrics.last24h') },
  { id: '7d', label: '7 d', phrase: t('metrics.last7d') },
  { id: '30d', label: '30 d', phrase: t('metrics.last30d') },
]

type Tab = 'cpu' | 'mem' | 'net' | 'disk'

const TABS: { id: Tab; label: string }[] = [
  { id: 'cpu', label: 'CPU' },
  { id: 'mem', label: t('metrics.memory') },
  { id: 'net', label: t('metrics.network') },
  { id: 'disk', label: t('metrics.diskIO') },
]

// Los mismos valores que tokens.css: el canvas no lee variables CSS.
const ACCENT = '#7ab8ff'
const SECONDARY = '#a1a1a6'
const FILL = 'rgba(122, 184, 255, 0.08)'

// Umbrales de disco del spec: aviso desde 70 %, crítico desde 85 %.
const DISK_WARN = 70
const DISK_CRIT = 85

// shortcut: umbrales de aviso fijos; leerlos de las reglas de alerta en el hito 5.
const CPU_WARN = 85
const MEM_WARN = 0.9

// Los reinicios recientes de la tabla cubren esta ventana (la del servidor, restartWindow).
const RESTART_WINDOW_MIN = 10

function errorText(error: unknown, fallback: string): string {
  return error instanceof ApiError ? apiErrorText(error) : fallback
}

export function MetricsPage() {
  const [range, setRange] = useState<RangeId>('24h')
  const host = useHost()
  const metrics = useHostMetrics(range)
  const info = metrics.data?.info

  const hardware = [host.data?.hostname, info?.cpu_model, info && info.mem_total > 0 ? formatBytes(info.mem_total) : '']
    .filter(Boolean)
    .concat(info ? [t('metrics.sample', { n: info.interval_s })] : [])

  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <div className={styles.headerText}>
          <h1 className={shared.title}>{t('nav.metrics')}</h1>
          <p className={`${shared.subtitle} mono`}>{hardware.join(' · ') || ' '}</p>
        </div>
        <div role="group" aria-label={t('metrics.range')} className={styles.range}>
          {RANGES.map((r) => (
            <button
              key={r.id}
              type="button"
              className={styles.rangeButton}
              aria-pressed={range === r.id}
              onClick={() => setRange(r.id)}
            >
              {r.label}
            </button>
          ))}
        </div>
      </header>

      <HostCard
        range={range}
        data={metrics.data}
        loading={metrics.isPending}
        error={metrics.isError ? errorText(metrics.error, t('metrics.loadError')) : null}
      />

      <div className={styles.lower}>
        <ContainersCard />
        <DisksCard />
      </div>
    </div>
  )
}

function signed(n: number): string {
  if (n > 0) return `+${n}`
  if (n < 0) return `−${Math.abs(n)}`
  return '±0'
}

function HostCard({ range, data, loading, error }: { range: RangeId; data?: HostMetrics; loading: boolean; error: string | null }) {
  const [tab, setTab] = useState<Tab>('cpu')
  const phrase = RANGES.find((r) => r.id === range)!.phrase
  const series = data?.series
  const memTotal = data?.current?.mem_total || data?.info.mem_total || undefined

  // Los arrays vienen del caché de la consulta: mientras no cambien los datos, el gráfico no se redibuja.
  const chart = useMemo(() => {
    if (!series) return null
    const line = (label: string, values: number[], color: string, fill?: string): ChartSeries => ({ label, values, color, fill })
    switch (tab) {
      case 'cpu':
        return { series: [line('CPU', series.cpu, ACCENT, FILL)], format: (v: number) => formatPercent(v, 0), yMax: 100, limit: CPU_WARN, limitLabel: t('metrics.warnSustained', { v: formatPercent(CPU_WARN, 0) }) }
      case 'mem':
        return { series: [line(t('metrics.memory'), series.mem, ACCENT, FILL)], format: formatBytes, yMax: memTotal, limit: memTotal && memTotal * MEM_WARN, limitLabel: t('metrics.warnAt', { v: formatPercent(MEM_WARN * 100, 0) }) }
      case 'net':
        return { series: [line(t('metrics.in'), series.net_rx, ACCENT), line(t('metrics.out'), series.net_tx, SECONDARY)], format: formatRate, yMax: undefined }
      case 'disk':
        return { series: [line(t('metrics.read'), series.disk_read, ACCENT), line(t('metrics.write'), series.disk_write, SECONDARY)], format: formatRate, yMax: undefined }
    }
  }, [series, tab, memTotal])

  const cur = data?.current
  const avg = data?.stats.cpu_avg_24h
  const tempMax = data?.stats.temp_max_24h

  return (
    <section aria-labelledby="h-host" className={styles.hostCard}>
      <div className={styles.cardHead}>
        <h2 id="h-host" className={styles.cardTitle}>
          Host
        </h2>
        <div role="tablist" aria-label={t('metrics.chartTabs')} className={styles.tabs}>
          {TABS.map((x) => (
            <button key={x.id} type="button" role="tab" className={styles.tab} aria-selected={tab === x.id} onClick={() => setTab(x.id)}>
              {x.label}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <p role="alert" className={shared.error}>
          {error}
        </p>
      )}
      {loading && <p className={styles.loading}>{t('metrics.loading')}</p>}

      {data && (
        <>
          <dl className={styles.stats}>
            <Stat
              label="CPU"
              value={cur ? formatPercent(cur.cpu, 0) : '—'}
              sub={cur && avg != null ? t('metrics.vsAvg', { v: signed(Math.round(cur.cpu - avg)) }) : t('metrics.noAvg')}
            />
            <Stat
              label={t('metrics.load')}
              value={cur ? formatNumber(cur.load1, 2) : '—'}
              sub={cur ? `${formatNumber(cur.load5, 2)} · ${formatNumber(cur.load15, 2)} · ${t('metrics.threads', { n: data.info.threads })}` : ' '}
            />
            <Stat
              label={t('metrics.temp')}
              value={cur?.temp != null ? formatTemp(cur.temp) : '—'}
              sub={tempMax != null ? t('metrics.tempMax', { v: formatTemp(tempMax) }) : t('metrics.noSensor')}
            />
            <Stat
              label={data.info.net_iface ? `${t('metrics.network')} ${data.info.net_iface}` : t('metrics.network')}
              value={cur ? formatRate(cur.net_rx) : '—'}
              sub={cur ? t('metrics.netSub', { v: formatRate(cur.net_tx) }) : ' '}
            />
          </dl>

          {chart && series && series.t.length > 0 ? (
            <MetricChart
              t={series.t}
              step={series.step_s}
              series={chart.series}
              format={chart.format}
              yMax={chart.yMax}
              limit={chart.limit}
              limitLabel={chart.limitLabel}
              label={t('metrics.chartLabel', { tab: TABS.find((x) => x.id === tab)!.label, range: phrase })}
            />
          ) : (
            <p className={styles.empty}>{t('metrics.noSamples')}</p>
          )}
        </>
      )}
    </section>
  )
}

function Stat({ label, value, sub }: { label: string; value: string; sub: string }) {
  return (
    <div className={styles.stat}>
      <dt className={styles.statLabel}>{label}</dt>
      <dd className={`${styles.statValue} mono`}>{value}</dd>
      <dd className={`${styles.statSub} mono`}>{sub}</dd>
    </div>
  )
}

const STATE: Record<string, { label: string; dot: string; text: string }> = {
  running: { label: t('state.running'), dot: 'var(--up)', text: 'var(--text-2)' },
  restarting: { label: t('state.restarting'), dot: 'var(--down)', text: 'var(--down-log)' },
  paused: { label: t('state.paused'), dot: 'var(--warn)', text: 'var(--warn)' },
  exited: { label: t('state.stopped'), dot: 'var(--text-muted)', text: 'var(--text-muted)' },
}

function stateOf(state: string) {
  return STATE[state] ?? { label: state === 'dead' || state === 'created' ? t('state.stopped') : state, dot: 'var(--text-muted)', text: 'var(--text-muted)' }
}

function ContainersCard() {
  const { data, isPending, isError, error } = useContainerMetrics()
  const [picked, setPicked] = useState<string | null>(null)
  const list = data?.containers ?? []
  const selected = list.find((c) => c.name === picked) ?? list[0] ?? null

  return (
    <section aria-labelledby="h-ct" className={styles.containers}>
      <div className={styles.containersHead}>
        <h2 id="h-ct" className={styles.cardTitle}>
          {t('containers.title')}
        </h2>
        {list.length > 0 && <span className={`${styles.hint} mono`}>{t('containers.pickHint', { n: list.length })}</span>}
      </div>

      {isPending && <p className={styles.empty}>{t('containers.loading')}</p>}
      {isError && (
        <p role="alert" className={styles.dockerError}>
          {errorText(error, t('containers.loadError'))}
        </p>
      )}
      {data?.docker_error && (
        <p role="alert" className={styles.dockerError}>
          {t('containers.noDocker', { v: data.docker_error })}
        </p>
      )}
      {data && !data.docker_error && list.length === 0 && (
        <p className={styles.empty}>{t('containers.empty')}</p>
      )}

      {list.length > 0 && (
        <div className={styles.tableWrap}>
          <table className={styles.table}>
            <thead>
              <tr>
                <th scope="col">{t('containers.name')}</th>
                <th scope="col">{t('containers.state')}</th>
                <th scope="col" className={`${styles.num} ${styles.sorted}`}>
                  CPU ↓
                </th>
                <th scope="col" className={styles.num}>
                  {t('metrics.memory')}
                </th>
                <th scope="col" className={styles.num}>
                  {t('containers.net')}
                </th>
                <th scope="col" className={styles.num}>
                  {t('containers.restarts')}
                </th>
              </tr>
            </thead>
            <tbody>
              {list.map((c) => (
                <ContainerRow key={c.name} c={c} selected={c.name === selected?.name} onPick={() => setPicked(c.name)} />
              ))}
            </tbody>
          </table>
        </div>
      )}

      {selected && <History key={selected.name} c={selected} />}
    </section>
  )
}

function ContainerRow({ c, selected, onPick }: { c: ContainerMetric; selected: boolean; onPick: () => void }) {
  const st = stateOf(c.state)
  const running = c.state === 'running'
  const recent = c.restarts_recent > 0
  return (
    <tr className={selected ? styles.rowSelected : undefined}>
      <td>
        <button type="button" className={`${styles.pick} mono`} aria-pressed={selected} onClick={onPick}>
          {c.name}
          <span className={styles.image}>{c.image}</span>
        </button>
      </td>
      <td>
        <span className={styles.state} style={{ color: st.text }}>
          <span aria-hidden="true" className={styles.dot} style={{ background: st.dot }} />
          {st.label}
        </span>
      </td>
      <td className={`${styles.num} mono`}>{running ? formatPercent(c.cpu, 1) : '—'}</td>
      <td className={`${styles.num} mono`}>
        {running ? (
          <>
            {formatBytes(c.mem)}
            <span className={styles.limit}> / {c.mem_limit > 0 ? formatBytes(c.mem_limit) : t('containers.noLimit')}</span>
          </>
        ) : (
          '—'
        )}
      </td>
      <td className={`${styles.num} mono`} style={{ color: 'var(--text-2)' }}>
        {running && c.net_rx !== null && c.net_tx !== null ? formatRatePair(c.net_rx, c.net_tx) : '—'}
      </td>
      <td className={`${styles.num} mono`} style={{ color: recent ? 'var(--down-log)' : 'var(--text-2)' }}>
        {recent ? t('containers.recentRestarts', { n: c.restarts_recent, min: RESTART_WINDOW_MIN }) : c.restarts}
      </td>
    </tr>
  )
}

const LEAK_MIN_SPAN = 2 * 86_400
const LEAK_MIN_BYTES = 50 * 1024 ** 2

/** Posible fuga: sin reinicios y la memoria sube al menos un 20 % y 50 MB entre el principio y el final. */
export function memoryLeak({ mem, restarts_7d }: ContainerHistory): { grown: number; days: number } | null {
  const span = mem.t.length > 0 ? mem.t[mem.t.length - 1] - mem.t[0] : 0
  if (restarts_7d > 0 || span < LEAK_MIN_SPAN) return null
  // Promedio del primer y del último 10 %, para que un pico suelto no cuente.
  const n = Math.max(1, Math.floor(mem.v.length / 10))
  const avg = (v: number[]) => v.reduce((a, b) => a + b, 0) / v.length
  const first = avg(mem.v.slice(0, n))
  const grown = avg(mem.v.slice(-n)) - first
  if (grown < LEAK_MIN_BYTES || grown < first * 0.2) return null
  return { grown, days: Math.floor(span / 86_400) }
}

function restartsText(n: number): string {
  return n === 1 ? t('containers.restartOne') : t('containers.restartMany', { n })
}

function historyNote(c: ContainerMetric, history?: ContainerHistory): { text: string; warn: boolean; logs?: boolean } {
  if (c.restarts_recent > 0) {
    return { text: t('containers.restartsIn', { restarts: restartsText(c.restarts_recent), min: RESTART_WINDOW_MIN }), warn: true, logs: true }
  }
  if (c.state !== 'running') return { text: stateOf(c.state).label, warn: false }
  const leak = history && memoryLeak(history)
  if (leak) {
    return { text: t('containers.leak', { v: formatBytes(leak.grown), d: leak.days }), warn: true }
  }
  if (c.mem_limit === 0) return { text: t('containers.noMemLimit'), warn: true }
  if (!history) return { text: '', warn: false }
  if (history.last_restart !== null) {
    const when = formatRelative(new Date(history.last_restart * 1000).toISOString())
    return { text: `${restartsText(history.restarts_7d)} ${when}`, warn: false }
  }
  return { text: t('containers.stable'), warn: false }
}

function History({ c }: { c: ContainerMetric }) {
  const { data, isPending, isError } = useContainerHistory(c.name)
  const note = historyNote(c, data)
  const memSeries = useMemo<ChartSeries[]>(
    () => (data ? [{ label: t('metrics.memory'), values: data.mem.v, color: ACCENT, fill: FILL }] : []),
    [data],
  )
  const cpuSeries = useMemo<ChartSeries[]>(
    () => (data ? [{ label: 'CPU', values: data.cpu.v, color: SECONDARY }] : []),
    [data],
  )
  const cpuMax = data && data.cpu.v.length > 0 ? Math.max(...data.cpu.v) : null

  return (
    <div className={styles.history}>
      <div className={styles.historyHead}>
        <h3 className={styles.historyTitle}>
          {t('containers.historyOf')} <span className="mono">{c.name}</span>
        </h3>
        <span className={`${styles.note} mono`} style={{ color: note.warn ? 'var(--warn)' : 'var(--text-muted)' }}>
          {note.text}
          {note.logs && (
            <>
              {' · '}
              <Link to="/logs">{t('containers.seeLogs')}</Link>
            </>
          )}
        </span>
      </div>

      {isPending && <p className={styles.loading}>{t('containers.historyLoading')}</p>}
      {isError && <p className={styles.loading}>{t('containers.noHistory')}</p>}
      {data && (
        <div className={styles.mini}>
          <div className={styles.miniChart}>
            <div className={styles.miniHead}>
              <span>{t('containers.mem7d')}</span>
              <span className="mono">{data.mem_limit > 0 ? t('containers.limit', { v: formatBytes(data.mem_limit) }) : t('containers.limitUnset')}</span>
            </div>
            <MetricChart
              t={data.mem.t}
              step={data.mem.step_s}
              series={memSeries}
              format={formatBytes}
              limit={data.mem_limit > 0 ? data.mem_limit : undefined}
              height={140}
              interactive={false}
              label={t('containers.memLabel', { name: c.name })}
            />
          </div>
          <div className={styles.miniChart}>
            <div className={styles.miniHead}>
              <span>CPU · 24 h</span>
              <span className="mono">{cpuMax !== null ? t('containers.max', { v: formatPercent(cpuMax, 1) }) : ''}</span>
            </div>
            <MetricChart
              t={data.cpu.t}
              step={data.cpu.step_s}
              series={cpuSeries}
              format={(v) => formatPercent(v, 1)}
              height={140}
              interactive={false}
              label={t('containers.cpuLabel', { name: c.name })}
            />
          </div>
        </div>
      )}
    </div>
  )
}

function DisksCard() {
  const { data, isError, error } = useDisks()
  return (
    <section aria-labelledby="h-disk" className={styles.disks}>
      <h2 id="h-disk" className={styles.cardTitle}>
        {t('disks.title')}
      </h2>
      {isError && (
        <p role="alert" className={shared.error}>
          {errorText(error, t('disks.loadError'))}
        </p>
      )}
      {data?.length === 0 && <p className={styles.loading}>{t('disks.none')}</p>}
      {data?.map((d) => <DiskRow key={d.device} d={d} />)}
      <p className={styles.smart}>{t('disks.smart')}</p>
    </section>
  )
}

function DiskRow({ d }: { d: Disk }) {
  const pct = d.total > 0 ? (d.used / d.total) * 100 : 0
  const warn = pct >= DISK_WARN
  const color = pct >= DISK_CRIT ? 'var(--down-log)' : warn ? 'var(--warn)' : undefined
  return (
    <div className={styles.disk}>
      <div className={`${styles.diskHead} mono`}>
        <span>
          {d.mount} <span className={styles.device}>{d.device}</span>
        </span>
        <span style={{ color }}>{formatPercent(pct, 0)}</span>
      </div>
      <div aria-hidden="true" className={styles.track}>
        <div className={styles.fill} style={{ width: `${Math.min(100, pct)}%`, background: color ?? 'var(--text-2)' }} />
      </div>
      <span className={`${styles.diskMeta} mono`}>
        {formatBytesPair(d.used, d.total)}
        {warn ? ` · ${t('disks.warnFrom', { v: formatPercent(DISK_WARN, 0) })}` : ''}
      </span>
    </div>
  )
}
