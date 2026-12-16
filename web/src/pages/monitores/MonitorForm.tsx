import { useState, type FormEvent } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import { ApiError } from '../../api/client'
import {
  useContainers,
  useCreateMonitor,
  useDeleteMonitor,
  useMonitor,
  useTestMonitor,
  useUpdateMonitor,
  type Kind,
  type Monitor,
  type MonitorConfig,
  type Settings,
} from '../../api/monitors'
import { BackIcon } from '../../components/icons'
import { formatSeconds } from '../../lib/format'
import { KIND_LABELS } from './status'
import { TestPanel } from './TestPanel'
import shared from './shared.module.css'
import styles from './MonitorForm.module.css'

const KINDS: Kind[] = ['http', 'tcp', 'ping', 'dns', 'docker']
const INTERVALS = [30, 60, 120, 300, 900]
const TIMEOUTS = [5, 10, 30]
const RETRIES = [1, 2, 3, 5]
const CERT_WARN_DAYS = 14

const TARGET_LABEL: Record<Kind, string> = {
  http: 'URL',
  tcp: 'Host y puerto',
  ping: 'Host',
  dns: 'Nombre a resolver',
  docker: 'Contenedor',
}

const TARGET_PLACEHOLDER: Record<Kind, string> = {
  http: 'vault.casa.lan',
  tcp: '192.168.1.10:25565',
  ping: '192.168.1.1',
  dns: 'casa.lan',
  docker: 'cloudflared',
}

type Scheme = 'https://' | 'http://'

/** Separa el protocolo de una URL; `scheme` es undefined si no lo trae. */
function splitURL(url: string): { scheme?: Scheme; rest: string } {
  const m = /^\s*(https?:\/\/)(.*)$/i.exec(url)
  return m ? { scheme: m[1].toLowerCase() as Scheme, rest: m[2] } : { rest: url }
}

type Values = {
  name: string
  kind: Kind
  /** Solo HTTP: `target` guarda lo que va detrás del protocolo. */
  scheme: Scheme
  target: string
  method: string
  acceptedCodes: string
  keyword: string
  certWarn: boolean
  followRedirects: boolean
  ignoreTLS: boolean
  dnsServer: string
  recordType: string
  expected: string
  interval: number
  timeout: number
  retries: number
  slowMs: number
}

const EMPTY: Values = {
  name: '',
  kind: 'http',
  scheme: 'https://',
  target: '',
  method: 'GET',
  acceptedCodes: '200–299',
  keyword: '',
  certWarn: true,
  followRedirects: true,
  ignoreTLS: false,
  dnsServer: '',
  recordType: 'A',
  expected: '',
  interval: 60,
  timeout: 10,
  retries: 3,
  slowMs: 500,
}

function fromMonitor(m: Monitor): Values {
  const s = m.settings
  const url = m.kind === 'http' ? splitURL(m.target) : { rest: m.target }
  return {
    name: m.name,
    kind: m.kind,
    scheme: url.scheme ?? 'https://',
    target: url.rest,
    method: s.method ?? 'GET',
    acceptedCodes: s.accepted_codes ?? '200–299',
    keyword: s.keyword ?? '',
    certWarn: (s.cert_warn_days ?? 0) > 0,
    followRedirects: s.follow_redirects ?? false,
    ignoreTLS: s.ignore_tls ?? false,
    dnsServer: s.dns_server ?? '',
    recordType: s.record_type ?? 'A',
    expected: s.expected ?? '',
    interval: m.interval_s,
    timeout: m.timeout_s,
    retries: m.retries,
    slowMs: m.slow_ms,
  }
}

/** Solo viajan las opciones del tipo elegido: el servidor descarta el resto, pero así el borrador queda limpio. */
function toConfig(v: Values): MonitorConfig {
  let settings: Settings = {}
  if (v.kind === 'http') {
    settings = {
      method: v.method,
      accepted_codes: v.acceptedCodes,
      keyword: v.keyword,
      follow_redirects: v.followRedirects,
      ignore_tls: v.ignoreTLS,
      cert_warn_days: v.certWarn ? CERT_WARN_DAYS : 0,
    }
  } else if (v.kind === 'dns') {
    settings = { dns_server: v.dnsServer, record_type: v.recordType, expected: v.expected }
  }
  return {
    name: v.name,
    kind: v.kind,
    target: (v.kind === 'http' ? v.scheme : '') + v.target.trim(),
    settings,
    interval_s: v.interval,
    timeout_s: v.timeout,
    retries: v.retries,
    slow_ms: v.slowMs,
  }
}

/** "entre 2 y 3 min": una sola unidad para el rango, la mayor en la que ambos extremos son exactos. */
function betweenText(lo: number, hi: number): string {
  if (lo % 60 === 0 && hi % 60 === 0) return `entre ${lo / 60} y ${hi / 60}\u00a0min`
  return `entre ${lo} y ${hi}\u00a0s`
}

/** Una caída se avisa al fallar `retries` chequeos seguidos: entre (retries-1) y retries intervalos tras empezar. */
export function detectionText(interval: number, retries: number): string {
  const when =
    retries === 1 ? `hasta ${formatSeconds(interval)}` : betweenText((retries - 1) * interval, retries * interval)
  return `con estos valores, una caída se avisa ${when} después de empezar`
}

function message(err: unknown, fallback: string): string {
  return err instanceof ApiError ? err.message : fallback
}

export function MonitorFormPage() {
  const { id } = useParams()
  const editingId = id ? Number(id) : null
  const { data: monitor, isPending, isError, error } = useMonitor(editingId)

  if (editingId !== null) {
    if (isPending) return <p style={{ margin: 0, color: 'var(--text-2)' }}>Cargando monitor…</p>
    if (isError) {
      return (
        <>
          <Back />
          <p role="alert" className={shared.error}>
            {error instanceof ApiError && error.status === 404 ? 'No existe ese monitor' : message(error, 'No se pudo cargar el monitor')}
          </p>
        </>
      )
    }
  }
  return <MonitorForm monitor={monitor} />
}

function Back() {
  return (
    <Link to="/monitores" className={styles.back}>
      <BackIcon />
      Monitores
    </Link>
  )
}

function MonitorForm({ monitor }: { monitor?: Monitor }) {
  const navigate = useNavigate()
  const [values, setValues] = useState<Values>(monitor ? fromMonitor(monitor) : EMPTY)
  const [confirmDelete, setConfirmDelete] = useState(false)

  const create = useCreateMonitor()
  const update = useUpdateMonitor(monitor?.id ?? 0)
  const remove = useDeleteMonitor()
  const test = useTestMonitor()
  const containers = useContainers(values.kind === 'docker')

  const saving = create.isPending || update.isPending
  const saveError = create.error ?? update.error ?? remove.error

  function set<K extends keyof Values>(key: K, value: Values[K]) {
    setValues((v) => ({ ...v, [key]: value }))
  }

  function pickKind(kind: Kind) {
    // El destino de un tipo no sirve en otro (una URL no es un host): se limpia.
    setValues((v) => (v.kind === kind ? v : { ...v, kind, target: '' }))
    test.reset()
  }

  function typeTarget(value: string) {
    // Si pegan una URL completa, su protocolo pasa al desplegable para no duplicarlo.
    const url = values.kind === 'http' ? splitURL(value) : { rest: value }
    setValues((v) => ({ ...v, scheme: url.scheme ?? v.scheme, target: url.rest }))
  }

  function pickInterval(interval: number) {
    // El timeout debe ser menor que el intervalo: si ya no cabe, baja al mayor que sí.
    setValues((v) => {
      const fits = TIMEOUTS.filter((t) => t < interval)
      return { ...v, interval, timeout: v.timeout < interval ? v.timeout : (fits.at(-1) ?? v.timeout) }
    })
  }

  async function submit(e: FormEvent) {
    e.preventDefault()
    const config = toConfig(values)
    try {
      const saved = monitor ? await update.mutateAsync(config) : await create.mutateAsync(config)
      navigate(`/monitores/${saved.id}`)
    } catch {
      // el mensaje del servidor ya queda en saveError
    }
  }

  async function confirmRemove() {
    if (!monitor) return
    try {
      await remove.mutateAsync(monitor.id)
      navigate('/monitores')
    } catch {
      setConfirmDelete(false)
    }
  }

  const isHttps = values.scheme === 'https://'

  return (
    <>
      <header className={styles.header}>
        <Back />
        <h1 className={shared.title}>{monitor ? 'Editar monitor' : 'Nuevo monitor'}</h1>
      </header>

      <div className={styles.layout}>
        <form className={styles.form} onSubmit={submit} noValidate>
          <fieldset className={styles.fieldset}>
            <legend className={styles.legend}>Tipo</legend>
            <div role="radiogroup" aria-label="Tipo de monitor" className={styles.kinds}>
              {KINDS.map((k) => (
                <button
                  key={k}
                  type="button"
                  role="radio"
                  aria-checked={values.kind === k}
                  className={styles.kind}
                  onClick={() => pickKind(k)}
                >
                  <span className={styles.kindLabel}>{KIND_LABELS[k].label}</span>
                  <span className={styles.kindHint}>{KIND_LABELS[k].hint}</span>
                </button>
              ))}
            </div>
          </fieldset>

          <fieldset className={styles.fieldset}>
            <legend className={styles.legend}>Destino</legend>
            <div className={styles.row}>
              <label className={styles.field}>
                Nombre
                <input
                  className={styles.input}
                  type="text"
                  value={values.name}
                  maxLength={80}
                  placeholder="Vaultwarden"
                  onChange={(e) => set('name', e.target.value)}
                />
              </label>
              <div className={styles.field}>
                <label htmlFor="destino">{TARGET_LABEL[values.kind]}</label>
                <div className={styles.url}>
                  {values.kind === 'http' && (
                    <select
                      aria-label="Protocolo"
                      className={`${styles.input} ${styles.scheme} mono`}
                      value={values.scheme}
                      onChange={(e) => set('scheme', e.target.value as Scheme)}
                    >
                      <option>https://</option>
                      <option>http://</option>
                    </select>
                  )}
                  <input
                    id="destino"
                    className={`${styles.input} mono`}
                    type="text"
                    value={values.target}
                    placeholder={TARGET_PLACEHOLDER[values.kind]}
                    list={values.kind === 'docker' ? 'contenedores' : undefined}
                    autoCapitalize="off"
                    autoCorrect="off"
                    spellCheck={false}
                    onChange={(e) => typeTarget(e.target.value)}
                  />
                </div>
                {values.kind === 'docker' && (
                  <datalist id="contenedores">
                    {containers.data?.map((c) => <option key={c} value={c} />)}
                  </datalist>
                )}
              </div>
            </div>

            {values.kind === 'http' && (
              <>
                <div className={styles.row}>
                  <label className={styles.field}>
                    Método
                    <select
                      className={`${styles.input} mono`}
                      value={values.method}
                      onChange={(e) => set('method', e.target.value)}
                    >
                      <option>GET</option>
                      <option>HEAD</option>
                      <option>POST</option>
                    </select>
                  </label>
                  <label className={styles.field}>
                    Códigos aceptados
                    <input
                      className={`${styles.input} mono`}
                      type="text"
                      value={values.acceptedCodes}
                      onChange={(e) => set('acceptedCodes', e.target.value)}
                    />
                  </label>
                  <label className={styles.field}>
                    <span>
                      Palabra clave<span className={styles.optional}>opcional</span>
                    </span>
                    <input
                      className={`${styles.input} mono`}
                      type="text"
                      value={values.keyword}
                      placeholder="Bitwarden"
                      onChange={(e) => set('keyword', e.target.value)}
                    />
                  </label>
                </div>
                <div className={styles.checks}>
                  <label className={styles.check}>
                    <input
                      type="checkbox"
                      checked={values.certWarn}
                      disabled={!isHttps}
                      onChange={(e) => set('certWarn', e.target.checked)}
                    />
                    <span>
                      Avisar si el certificado vence en menos de <span className="mono">{CERT_WARN_DAYS}&nbsp;d</span>
                    </span>
                  </label>
                  <label className={styles.check}>
                    <input
                      type="checkbox"
                      checked={values.followRedirects}
                      onChange={(e) => set('followRedirects', e.target.checked)}
                    />
                    Seguir redirecciones
                  </label>
                  <label className={styles.check}>
                    <input
                      type="checkbox"
                      checked={values.ignoreTLS}
                      disabled={!isHttps}
                      onChange={(e) => set('ignoreTLS', e.target.checked)}
                    />
                    Aceptar certificados autofirmados
                  </label>
                </div>
              </>
            )}

            {values.kind === 'dns' && (
              <div className={styles.row}>
                <label className={styles.field}>
                  <span>
                    Servidor DNS<span className={styles.optional}>opcional</span>
                  </span>
                  <input
                    className={`${styles.input} mono`}
                    type="text"
                    value={values.dnsServer}
                    placeholder="192.168.1.2"
                    onChange={(e) => set('dnsServer', e.target.value)}
                  />
                </label>
                <label className={styles.field}>
                  Registro
                  <select
                    className={`${styles.input} mono`}
                    value={values.recordType}
                    onChange={(e) => set('recordType', e.target.value)}
                  >
                    <option>A</option>
                    <option>AAAA</option>
                    <option>CNAME</option>
                    <option>TXT</option>
                  </select>
                </label>
                <label className={styles.field}>
                  <span>
                    Respuesta esperada<span className={styles.optional}>opcional</span>
                  </span>
                  <input
                    className={`${styles.input} mono`}
                    type="text"
                    value={values.expected}
                    placeholder="192.168.1.10"
                    onChange={(e) => set('expected', e.target.value)}
                  />
                </label>
              </div>
            )}

            {values.kind === 'docker' && (
              <p className={styles.note}>
                Lee el estado desde el socket de Docker. Cuenta como caído si el contenedor no está en{' '}
                <span className="mono">running</span> o si su healthcheck responde <span className="mono">unhealthy</span>
              </p>
            )}
          </fieldset>

          <fieldset className={styles.fieldset}>
            <legend className={styles.legend}>Frecuencia</legend>
            <div className={styles.row}>
              <label className={styles.field}>
                Intervalo
                <select
                  className={`${styles.input} mono`}
                  value={values.interval}
                  onChange={(e) => pickInterval(Number(e.target.value))}
                >
                  {INTERVALS.map((s) => (
                    <option key={s} value={s}>
                      {formatSeconds(s)}
                    </option>
                  ))}
                </select>
              </label>
              <label className={styles.field}>
                Timeout
                <select
                  className={`${styles.input} mono`}
                  value={values.timeout}
                  onChange={(e) => set('timeout', Number(e.target.value))}
                >
                  {TIMEOUTS.map((s) => (
                    <option key={s} value={s} disabled={s >= values.interval}>
                      {formatSeconds(s)}
                    </option>
                  ))}
                </select>
              </label>
              <label className={styles.field}>
                Reintentos antes de avisar
                <select
                  className={`${styles.input} mono`}
                  value={values.retries}
                  onChange={(e) => set('retries', Number(e.target.value))}
                >
                  {RETRIES.map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                </select>
              </label>
            </div>
            <p className={`${styles.hint} mono`}>{detectionText(values.interval, values.retries)}</p>
          </fieldset>

          <fieldset className={styles.fieldset} disabled>
            <legend className={styles.legend}>Avisar a</legend>
            <div className={styles.checks}>
              <label className={styles.check}>
                <input type="checkbox" />
                Telegram
              </label>
              <label className={styles.check}>
                <input type="checkbox" />
                Email
              </label>
            </div>
            <p className={styles.hint}>Los canales llegan con las alertas, en un próximo hito.</p>
          </fieldset>

          {saveError && (
            <p role="alert" className={shared.error}>
              {message(saveError, 'No se pudo guardar el monitor')}
            </p>
          )}

          <div className={styles.footer}>
            {monitor &&
              (confirmDelete ? (
                <span className={styles.confirm}>
                  ¿Eliminar este monitor y todo su historial?
                  <button
                    type="button"
                    className={`${shared.secondary} ${shared.small} ${shared.danger}`}
                    disabled={remove.isPending}
                    onClick={() => void confirmRemove()}
                  >
                    Sí, eliminar
                  </button>
                  <button type="button" className={`${shared.secondary} ${shared.small}`} onClick={() => setConfirmDelete(false)}>
                    No
                  </button>
                </span>
              ) : (
                <button
                  type="button"
                  className={`${shared.secondary} ${shared.danger}`}
                  onClick={() => setConfirmDelete(true)}
                >
                  Eliminar
                </button>
              ))}
            <span className={styles.spacer} />
            <Link to={monitor ? `/monitores/${monitor.id}` : '/monitores'} className={shared.secondary}>
              Cancelar
            </Link>
            <button type="submit" className={shared.primary} disabled={saving}>
              {saving ? 'Guardando…' : 'Guardar monitor'}
            </button>
          </div>
        </form>

        <aside aria-labelledby="prueba" className={`${styles.aside} ${shared.card}`}>
          <div className={styles.asideHead}>
            <h2 id="prueba" className={shared.cardTitle}>
              Prueba
            </h2>
            <button
              type="button"
              className={`${shared.secondary} ${shared.small}`}
              disabled={test.isPending}
              onClick={() => test.mutate({ config: toConfig(values) })}
            >
              Probar ahora
            </button>
          </div>
          {test.isIdle ? (
            <p className={styles.hint}>
              Comprueba el destino con estos valores, sin guardar el monitor. Verás el tiempo de cada fase y la respuesta.
            </p>
          ) : (
            <TestPanel result={test.data} pending={test.isPending} error={test.error} />
          )}
        </aside>
      </div>
    </>
  )
}
