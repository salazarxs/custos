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

const RANGES: { id: RangeId; label: string; phrase: string }[] = [
  { id: '1h', label: '1 h', phrase: 'la última hora' },
  { id: '24h', label: '24 h', phrase: 'las últimas 24 horas' },
  { id: '7d', label: '7 d', phrase: 'los últimos 7 días' },
  { id: '30d', label: '30 d', phrase: 'los últimos 30 días' },
]

type Tab = 'cpu' | 'mem' | 'net' | 'disk'

const TABS: { id: Tab; label: string }[] = [
  { id: 'cpu', label: 'CPU' },
  { id: 'mem', label: 'Memoria' },
  { id: 'net', label: 'Red' },
  { id: 'disk', label: 'Disco I/O' },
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
  return error instanceof ApiError ? error.message : fallback
}

export function MetricsPage() {
  const [range, setRange] = useState<RangeId>('24h')
  const host = useHost()
  const metrics = useHostMetrics(range)
  const info = metrics.data?.info

  const hardware = [host.data?.hostname, info?.cpu_model, info && info.mem_total > 0 ? formatBytes(info.mem_total) : '']
    .filter(Boolean)
    .concat(info ? [`muestra cada ${info.interval_s} s`] : [])

  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <div className={styles.headerText}>
          <h1 className={shared.title}>Métricas</h1>
          <p className={`${shared.subtitle} mono`}>{hardware.join(' · ') || ' '}</p>
        </div>
        <div role="group" aria-label="Rango de tiempo" className={styles.range}>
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
        error={metrics.isError ? errorText(metrics.error, 'No se pudieron cargar las métricas') : null}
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
        return { series: [line('CPU', series.cpu, ACCENT, FILL)], format: (v: number) => formatPercent(v, 0), yMax: 100, limit: CPU_WARN, limitLabel: `aviso ${formatPercent(CPU_WARN, 0)} sostenido 5 min` }
      case 'mem':
        return { series: [line('Memoria', series.mem, ACCENT, FILL)], format: formatBytes, yMax: memTotal, limit: memTotal && memTotal * MEM_WARN, limitLabel: `aviso ${formatPercent(MEM_WARN * 100, 0)}` }
      case 'net':
        return { series: [line('Entrada', series.net_rx, ACCENT), line('Salida', series.net_tx, SECONDARY)], format: formatRate, yMax: undefined }
      case 'disk':
        return { series: [line('Lectura', series.disk_read, ACCENT), line('Escritura', series.disk_write, SECONDARY)], format: formatRate, yMax: undefined }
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
        <div role="tablist" aria-label="Métrica del gráfico" className={styles.tabs}>
          {TABS.map((t) => (
            <button key={t.id} type="button" role="tab" className={styles.tab} aria-selected={tab === t.id} onClick={() => setTab(t.id)}>
              {t.label}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <p role="alert" className={shared.error}>
          {error}
        </p>
      )}
      {loading && <p className={styles.loading}>Cargando métricas…</p>}

      {data && (
        <>
          <dl className={styles.stats}>
            <Stat
              label="CPU"
              value={cur ? formatPercent(cur.cpu, 0) : '—'}
              sub={cur && avg != null ? `${signed(Math.round(cur.cpu - avg))} pts vs promedio 24 h` : 'sin promedio todavía'}
            />
            <Stat
              label="Carga 1 · 5 · 15 min"
              value={cur ? formatNumber(cur.load1, 2) : '—'}
              sub={cur ? `${formatNumber(cur.load5, 2)} · ${formatNumber(cur.load15, 2)} · ${data.info.threads} hilos` : ' '}
            />
            <Stat
              label="Temperatura CPU"
              value={cur?.temp != null ? formatTemp(cur.temp) : '—'}
              sub={tempMax != null ? `máx. 24 h ${formatTemp(tempMax)}` : 'sin sensor de temperatura'}
            />
            <Stat
              label={data.info.net_iface ? `Red ${data.info.net_iface}` : 'Red'}
              value={cur ? formatRate(cur.net_rx) : '—'}
              sub={cur ? `entrada · salida ${formatRate(cur.net_tx)}` : ' '}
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
              label={`${TABS.find((t) => t.id === tab)!.label} de ${phrase}`}
            />
          ) : (
            <p className={styles.empty}>Todavía no hay muestras: la primera llega en unos segundos.</p>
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
  running: { label: 'en ejecución', dot: 'var(--up)', text: 'var(--text-2)' },
  restarting: { label: 'reiniciando', dot: 'var(--down)', text: 'var(--down-log)' },
  paused: { label: 'en pausa', dot: 'var(--warn)', text: 'var(--warn)' },
  exited: { label: 'detenido', dot: 'var(--text-muted)', text: 'var(--text-muted)' },
}

function stateOf(state: string) {
  return STATE[state] ?? { label: state === 'dead' || state === 'created' ? 'detenido' : state, dot: 'var(--text-muted)', text: 'var(--text-muted)' }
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
          Contenedores
        </h2>
        {list.length > 0 && <span className={`${styles.hint} mono`}>{list.length} · elige uno para ver su historial</span>}
      </div>

      {isPending && <p className={styles.empty}>Cargando contenedores…</p>}
      {isError && (
        <p role="alert" className={styles.dockerError}>
          {errorText(error, 'No se pudieron cargar los contenedores')}
        </p>
      )}
      {data?.docker_error && (
        <p role="alert" className={styles.dockerError}>
          Sin acceso a Docker: {data.docker_error}
        </p>
      )}
      {data && !data.docker_error && list.length === 0 && (
        <p className={styles.empty}>Todavía no hay contenedores que mostrar.</p>
      )}

      {list.length > 0 && (
        <div className={styles.tableWrap}>
          <table className={styles.table}>
            <thead>
              <tr>
                <th scope="col">Nombre</th>
                <th scope="col">Estado</th>
                <th scope="col" className={`${styles.num} ${styles.sorted}`}>
                  CPU ↓
                </th>
                <th scope="col" className={styles.num}>
                  Memoria
                </th>
                <th scope="col" className={styles.num}>
                  Red ↓ / ↑
                </th>
                <th scope="col" className={styles.num}>
                  Reinicios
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
            <span className={styles.limit}> / {c.mem_limit > 0 ? formatBytes(c.mem_limit) : 'sin límite'}</span>
          </>
        ) : (
          '—'
        )}
      </td>
      <td className={`${styles.num} mono`} style={{ color: 'var(--text-2)' }}>
        {running && c.net_rx !== null && c.net_tx !== null ? formatRatePair(c.net_rx, c.net_tx) : '—'}
      </td>
      <td className={`${styles.num} mono`} style={{ color: recent ? 'var(--down-log)' : 'var(--text-2)' }}>
        {recent ? `${c.restarts_recent} en ${RESTART_WINDOW_MIN} min` : c.restarts}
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
  return `${n} ${n === 1 ? 'reinicio' : 'reinicios'}`
}

function historyNote(c: ContainerMetric, history?: ContainerHistory): { text: string; warn: boolean; logs?: boolean } {
  if (c.restarts_recent > 0) {
    return { text: `${restartsText(c.restarts_recent)} en ${RESTART_WINDOW_MIN} min`, warn: true, logs: true }
  }
  if (c.state !== 'running') return { text: stateOf(c.state).label, warn: false }
  const leak = history && memoryLeak(history)
  if (leak) {
    return { text: `memoria +${formatBytes(leak.grown)} en ${leak.days} d sin reinicios · posible fuga`, warn: true }
  }
  if (c.mem_limit === 0) return { text: 'sin límite de memoria configurado', warn: true }
  if (!history) return { text: '', warn: false }
  if (history.last_restart !== null) {
    const when = formatRelative(new Date(history.last_restart * 1000).toISOString())
    return { text: `${restartsText(history.restarts_7d)} ${when}`, warn: false }
  }
  return { text: 'estable', warn: false }
}

function History({ c }: { c: ContainerMetric }) {
  const { data, isPending, isError } = useContainerHistory(c.name)
  const note = historyNote(c, data)
  const memSeries = useMemo<ChartSeries[]>(
    () => (data ? [{ label: 'Memoria', values: data.mem.v, color: ACCENT, fill: FILL }] : []),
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
          Historial de <span className="mono">{c.name}</span>
        </h3>
        <span className={`${styles.note} mono`} style={{ color: note.warn ? 'var(--warn)' : 'var(--text-muted)' }}>
          {note.text}
          {note.logs && (
            <>
              {' · '}
              <Link to="/logs">ver logs</Link>
            </>
          )}
        </span>
      </div>

      {isPending && <p className={styles.loading}>Cargando historial…</p>}
      {isError && <p className={styles.loading}>Todavía no hay historial de este contenedor.</p>}
      {data && (
        <div className={styles.mini}>
          <div className={styles.miniChart}>
            <div className={styles.miniHead}>
              <span>Memoria · 7 d</span>
              <span className="mono">{data.mem_limit > 0 ? `límite ${formatBytes(data.mem_limit)}` : 'límite sin configurar'}</span>
            </div>
            <MetricChart
              t={data.mem.t}
              step={data.mem.step_s}
              series={memSeries}
              format={formatBytes}
              limit={data.mem_limit > 0 ? data.mem_limit : undefined}
              height={140}
              interactive={false}
              label={`Memoria de ${c.name} en los últimos 7 días`}
            />
          </div>
          <div className={styles.miniChart}>
            <div className={styles.miniHead}>
              <span>CPU · 24 h</span>
              <span className="mono">{cpuMax !== null ? `máx. ${formatPercent(cpuMax, 1)}` : ''}</span>
            </div>
            <MetricChart
              t={data.cpu.t}
              step={data.cpu.step_s}
              series={cpuSeries}
              format={(v) => formatPercent(v, 1)}
              height={140}
              interactive={false}
              label={`CPU de ${c.name} en las últimas 24 horas`}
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
        Discos
      </h2>
      {isError && (
        <p role="alert" className={shared.error}>
          {errorText(error, 'No se pudieron leer los discos')}
        </p>
      )}
      {data?.length === 0 && <p className={styles.loading}>No se encontraron discos montados.</p>}
      {data?.map((d) => <DiskRow key={d.device} d={d} />)}
      <p className={styles.smart}>La salud física de los discos (SMART) queda fuera de este MVP</p>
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
        {warn ? ` · aviso desde ${formatPercent(DISK_WARN, 0)}` : ''}
      </span>
    </div>
  )
}
