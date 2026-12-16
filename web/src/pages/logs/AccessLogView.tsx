import { memo, useMemo, useState, type ReactNode } from 'react'
import { ApiError } from '../../api/client'
import { useLogSources, useLogStream, type LogLine } from '../../api/logs'
import { useContainerMetrics } from '../../api/metrics'
import { apiErrorText, t } from '../../i18n'
import { parseFields, parseFilter, type Parsed } from '../../lib/logFields'
import shared from '../monitores/shared.module.css'
import styles from './LogsPage.module.css'
import { MAX_SOURCES, time, useStickToEnd } from './shared'

type Kind = 'all' | 'c' | 'u' | 'f'

const KINDS = [
  { id: 'all', label: 'logs.all' },
  { id: 'c', label: 'containers.title' },
  { id: 'u', label: 'logs.services' },
  { id: 'f', label: 'logs.host' },
] as const

// Cada línea se interpreta una sola vez, no en cada repintado.
const cache = new WeakMap<LogLine, Parsed | null>()
function parsed(line: LogLine): Parsed | null {
  let p = cache.get(line)
  if (p === undefined) cache.set(line, (p = parseFields(line.msg)))
  return p
}

export function AccessLogView({ tabs }: { tabs: ReactNode }) {
  const containers = useContainerMetrics()
  const sources = useLogSources()
  const groups = useMemo(
    () => [
      { kind: 'c', title: t('containers.title'), names: (containers.data?.containers ?? []).map((c) => c.name).sort() },
      { kind: 'u', title: t('logs.services'), names: sources.data?.units ?? [] },
      { kind: 'f', title: t('logs.host'), names: sources.data?.files ?? [] },
    ],
    [containers.data, sources.data],
  )
  // Nada marcado al entrar: puede haber cientos de servicios.
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set())
  const { lines, warnings, broken } = useLogStream([...selected])

  const [filter, setFilter] = useState('')
  const [kind, setKind] = useState<Kind>('all')
  const [asJson, setJson] = useState(true)
  const { panel, toEnd, onScroll } = useStickToEnd()

  const match = parseFilter(filter)
  const visible = lines.filter(
    (l) => selected.has(l.src) && (kind === 'all' || l.src[0] === kind) && (!match || match(l.msg, parsed(l)?.fields)),
  )
  const keys = [...new Set(lines.slice(-200).flatMap((l) => Object.keys(parsed(l)?.fields ?? {})))].sort()
  // El datalist sustituye todo el texto: cada sugerencia conserva los términos ya escritos.
  const prefix = filter.slice(0, filter.lastIndexOf(' ') + 1)

  const toggle = (id: string) =>
    setSelected((prev) => {
      const next = new Set(prev)
      if (!next.delete(id) && next.size < MAX_SOURCES) next.add(id)
      return next
    })

  const failed = sources.error ?? containers.error
  const notice = failed
    ? failed instanceof ApiError
      ? apiErrorText(failed)
      : t('logs.sourcesError')
    : broken
      ? t('logs.broken')
      : null

  return (
    <div className={styles.page}>
      <header className={styles.header}>
        <div className={styles.headerText}>
          <h1 className={shared.title}>Logs</h1>
          <p className={`${shared.subtitle} mono`}>{t('logs.accessSubtitle')}</p>
        </div>
      </header>

      {tabs}

      <div className={styles.columns}>
        <section aria-label={t('logs.sources')} className={`${styles.sources} ${styles.scroll}`}>
          {groups.map((g) => (
            <div key={g.kind} role="group" aria-label={g.title} className={styles.group}>
              <h2 className={styles.sourcesTitle}>{g.title}</h2>
              {g.kind === 'u' && sources.data?.journal_error && <p className={styles.empty}>{sources.data.journal_error}</p>}
              {g.names.length === 0 && <p className={styles.empty}>{t('logs.noSources')}</p>}
              {g.names.map((name) => {
                const id = `${g.kind}:${name}`
                return (
                  <button key={id} type="button" role="checkbox" aria-checked={selected.has(id)} className={styles.source} onClick={() => toggle(id)}>
                    <span aria-hidden="true" className={styles.box}>
                      <svg width="12" height="12" viewBox="0 0 12 12" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round">
                        <path d="M2.5 6.5l2.5 2.5 4.5-5" />
                      </svg>
                    </span>
                    <span className={`${styles.sourceName} ${styles.sourceText} mono`} title={name}>
                      {name}
                    </span>
                  </button>
                )
              })}
            </div>
          ))}
          {selected.size >= MAX_SOURCES && <p className={styles.empty}>{t('logs.max', { n: MAX_SOURCES })}</p>}
        </section>

        <section aria-label={t('logs.stream')} className={styles.stream}>
          <div className={styles.toolbar}>
            <div className={styles.search}>
              <input
                type="search"
                className="mono"
                list="log-fields"
                placeholder={t('logs.fieldFilter')}
                aria-label={t('logs.filterLabel')}
                aria-invalid={!match}
                value={filter}
                onChange={(e) => setFilter(e.target.value)}
              />
              <datalist id="log-fields">
                {keys.map((k) => (
                  <option key={k} value={`${prefix}${k}=`} />
                ))}
              </datalist>
            </div>
            <div role="group" aria-label={t('logs.origin')} className={styles.levels}>
              {KINDS.map((k) => (
                <button key={k.id} type="button" aria-pressed={kind === k.id} onClick={() => setKind(k.id)}>
                  {t(k.label)}
                </button>
              ))}
            </div>
            <div role="group" aria-label={t('logs.format')} className={styles.levels}>
              <button type="button" aria-pressed={asJson} onClick={() => setJson(true)}>
                JSON
              </button>
              <button type="button" aria-pressed={!asJson} onClick={() => setJson(false)}>
                {t('logs.plain')}
              </button>
            </div>
            <span className={`${styles.count} mono`}>{t('logs.sourceCount', { lines: visible.length, sources: selected.size })}</span>
          </div>

          {!match && <p role="alert" className={shared.error}>{t('logs.badRegex')}</p>}
          {notice && <p role="alert" className={shared.error}>{notice}</p>}
          {Object.entries(warnings)
            .filter(([src]) => selected.has(src))
            .map(([src, msg]) => (
              <p key={src} className={`${styles.warning} mono`}>
                {src.slice(2)}: {msg}
              </p>
            ))}

          <div ref={panel} role="log" aria-live="off" aria-label={t('logs.lines')} tabIndex={0} className={styles.log} onScroll={onScroll}>
            {visible.map((l) => (
              <Row key={l.id} line={l} asJson={asJson} />
            ))}
            {visible.length === 0 && <p className={styles.empty}>{t(selected.size === 0 ? 'logs.pickSource' : 'logs.empty')}</p>}
          </div>

          <div className={styles.footer}>
            <span className="mono">{t('logs.noHistory')}</span>
            <button type="button" onClick={toEnd}>
              {t('logs.toEnd')}
            </button>
          </div>
        </section>
      </div>
    </div>
  )
}

const Row = memo(function Row({ line, asJson }: { line: LogLine; asJson: boolean }) {
  const json = asJson ? parsed(line) : null
  return (
    <div className={`${styles.line} mono`} data-level={line.level}>
      <span className={styles.time}>{line.t > 0 ? time.format(line.t) : '—'}</span>
      <span className={styles.name} title={line.c}>
        {line.src[0] === 'f' ? line.c.slice(line.c.lastIndexOf('/') + 1) : line.c}
      </span>
      <span className={styles.level}>{line.level}</span>
      <span className={styles.msg}>{json ? JSON.stringify(json.value, null, 2) : line.msg}</span>
    </div>
  )
})
