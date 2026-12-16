import { memo, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { ApiError } from '../../api/client'
import { useLogStream, type LogLine } from '../../api/logs'
import { useContainerMetrics, type ContainerMetric } from '../../api/metrics'
import { formatBytes, formatPercent } from '../../lib/format'
import { passesLevel, prettyJson, type LevelFilter } from '../../lib/logLevel'
import shared from '../monitores/shared.module.css'
import styles from './LogsPage.module.css'

const LEVELS: { id: LevelFilter; label: string }[] = [
  { id: 'all', label: 'Todo' },
  { id: 'info', label: 'Info' },
  { id: 'warn', label: 'Aviso' },
  { id: 'error', label: 'Error' },
]

// El mismo tope que el servidor.
const MAX_CONTAINERS = 64

const time = new Intl.DateTimeFormat('es-ES', { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })

function statsOf(c: ContainerMetric): string {
  if (c.state === 'running') return `${formatPercent(c.cpu, 1)} · ${formatBytes(c.mem)}`
  if (c.state === 'restarting') return c.restarts_recent > 0 ? `reiniciando · ${c.restarts_recent} en 10 min` : 'reiniciando'
  return c.state === 'paused' ? 'en pausa' : 'detenido'
}

/** null si la expresión regular no es válida. */
function matcher(text: string, isRegex: boolean): ((s: string) => boolean) | null {
  if (!isRegex) {
    const needle = text.toLowerCase()
    return (s) => s.toLowerCase().includes(needle)
  }
  try {
    const re = new RegExp(text, 'i')
    return (s) => re.test(s)
  } catch {
    return null
  }
}

export function LogsPage() {
  const containers = useContainerMetrics()
  const list = useMemo(
    () => [...(containers.data?.containers ?? [])].sort((a, b) => a.name.localeCompare(b.name)),
    [containers.data],
  )
  // Se guardan los desmarcados: así un contenedor nuevo o que reinicia no cambia la elección.
  const [off, setOff] = useState<ReadonlySet<string>>(new Set())
  const selected = list.filter((c) => !off.has(c.name)).map((c) => c.name).slice(0, MAX_CONTAINERS)
  const { lines, warnings, broken } = useLogStream(selected)

  const [filter, setFilter] = useState('')
  const [isRegex, setRegex] = useState(false)
  const [level, setLevel] = useState<LevelFilter>('all')
  const [pretty, setPretty] = useState(true)
  const [frozen, setFrozen] = useState<LogLine[] | null>(null)

  const match = matcher(filter, isRegex)
  const on = new Set(selected)
  const visible = (frozen ?? lines).filter((l) => on.has(l.c) && passesLevel(l.level, level) && (!match || match(l.msg)))

  const panel = useRef<HTMLDivElement>(null)
  const stick = useRef(true)
  const toEnd = () => {
    stick.current = true
    if (panel.current) panel.current.scrollTop = panel.current.scrollHeight
  }
  useLayoutEffect(() => {
    if (stick.current) toEnd()
  })

  const toggle = (name: string) =>
    setOff((prev) => {
      const next = new Set(prev)
      if (!next.delete(name)) next.add(name)
      return next
    })

  const dockerError = containers.data?.docker_error
  const notice = containers.isError
    ? containers.error instanceof ApiError
      ? containers.error.message
      : 'No se pudieron cargar los contenedores'
    : dockerError
      ? `Sin acceso a Docker: ${dockerError}`
      : broken
        ? 'Se cortó la conexión con los logs; reintentando…'
        : null

  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <div className={styles.headerText}>
          <h1 className={shared.title}>Logs</h1>
          <p className={`${shared.subtitle} mono`}>en vivo desde Docker · muestra solo lo que Docker conserva</p>
        </div>
        <button type="button" className={styles.live} aria-pressed={!frozen} onClick={() => setFrozen(frozen ? null : lines)}>
          <span aria-hidden="true" className={styles.dot} style={{ background: frozen ? 'var(--text-muted)' : 'var(--up)' }} />
          {frozen ? 'En pausa' : 'En vivo'}
        </button>
      </header>

      <div className={styles.columns}>
        <section aria-labelledby="h-src" className={styles.sources}>
          <h2 id="h-src" className={styles.sourcesTitle}>
            Contenedores
          </h2>
          {containers.isPending && <p className={styles.empty}>Cargando contenedores…</p>}
          {list.map((c) => (
            <button key={c.name} type="button" role="checkbox" aria-checked={!off.has(c.name)} className={styles.source} onClick={() => toggle(c.name)}>
              <span aria-hidden="true" className={styles.box}>
                <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
                  <path d="M2.5 6.5l2.5 2.5 4.5-5" />
                </svg>
              </span>
              <span className={styles.sourceText}>
                <span className={`${styles.sourceName} mono`}>{c.name}</span>
                <span className={`${styles.stats} mono`}>{statsOf(c)}</span>
              </span>
              <span aria-hidden="true" className={styles.dot} style={{ background: c.state === 'running' ? 'var(--up)' : 'var(--down)' }} />
            </button>
          ))}
          {list.length - off.size > MAX_CONTAINERS && <p className={styles.empty}>Se siguen como máximo {MAX_CONTAINERS} a la vez.</p>}
        </section>

        <section aria-label="Flujo de logs" className={styles.stream}>
          <div className={styles.toolbar}>
            <div className={styles.search}>
              <input
                type="search"
                className="mono"
                placeholder="Filtrar"
                aria-label="Filtrar logs"
                aria-invalid={!match}
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
              <button type="button" className={`${styles.regex} mono`} aria-pressed={isRegex} aria-label="Usar expresión regular" onClick={() => setRegex(!isRegex)}>
                .*
              </button>
            </div>
            <div role="group" aria-label="Nivel" className={styles.levels}>
              {LEVELS.map((l) => (
                <button key={l.id} type="button" aria-pressed={level === l.id} onClick={() => setLevel(l.id)}>
                  {l.label}
                </button>
              ))}
            </div>
            <button type="button" className={styles.pretty} aria-pressed={pretty} onClick={() => setPretty(!pretty)}>
              <span aria-hidden="true" className="mono">
                {'{ }'}
              </span>
              JSON legible
            </button>
            <span className={`${styles.count} mono`}>
              {visible.length} líneas · {selected.length} contenedores
            </span>
          </div>

          {!match && <p role="alert" className={shared.error}>Expresión regular no válida</p>}
          {notice && <p role="alert" className={shared.error}>{notice}</p>}
          {Object.entries(warnings)
            .filter(([c]) => on.has(c))
            .map(([c, msg]) => (
              <p key={c} className={`${styles.warning} mono`}>
                {c}: {msg}
              </p>
            ))}

          <div
            ref={panel}
            role="log"
            aria-live="off"
            aria-label="Líneas de log"
            tabIndex={0}
            className={styles.log}
            onScroll={(e) => {
              const el = e.currentTarget
              stick.current = el.scrollHeight - el.scrollTop - el.clientHeight < 24
            }}
          >
            {visible.map((l) => (
              <Row key={l.id} line={l} pretty={pretty} />
            ))}
            {visible.length === 0 && <p className={styles.empty}>No hay líneas que mostrar.</p>}
          </div>

          <div className={styles.footer}>
            <span className="mono">sin historial persistente · para eso haría falta algo como Loki</span>
            <button type="button" onClick={toEnd}>
              Ir al final
            </button>
          </div>
        </section>
      </div>
    </div>
  )
}

const Row = memo(function Row({ line, pretty }: { line: LogLine; pretty: boolean }) {
  return (
    <div className={`${styles.line} mono`} data-level={line.level}>
      <span className={styles.time}>{line.t > 0 ? time.format(line.t) : '—'}</span>
      <span className={styles.name} title={line.c}>
        {line.c}
      </span>
      <span className={styles.level}>{line.level}</span>
      <span className={styles.msg}>{pretty ? prettyJson(line.msg) : line.msg}</span>
    </div>
  )
})
