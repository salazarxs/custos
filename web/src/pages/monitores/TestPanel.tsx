import { ApiError } from '../../api/client'
import type { TestResult } from '../../api/monitors'
import { formatMs } from '../../lib/format'
import styles from './shared.module.css'

type Props = {
  result?: TestResult
  pending: boolean
  error: Error | null
}

/** Resultado de "Probar ahora": veredicto, desglose de tiempos y respuesta cruda. */
export function TestPanel({ result, pending, error }: Props) {
  if (pending) return <p className={`${styles.subtitle} mono`}>Probando…</p>
  if (error) {
    return (
      <p role="alert" className={styles.error}>
        {error instanceof ApiError ? error.message : 'No se pudo hacer la prueba'}
      </p>
    )
  }
  if (!result) return null

  const total = Math.max(...result.phases.map((p) => p.start_ms + p.ms), 0.001)
  const verdict = result.latency_ms > 0 ? `${result.message} · ${formatMs(result.latency_ms)}` : result.message

  return (
    <div className={styles.test}>
      <div className={styles.testResult}>
        <span className={styles.testHead}>
          <span
            aria-hidden="true"
            className={styles.dot}
            style={{ background: result.ok ? 'var(--up)' : 'var(--down)' }}
          />
          <span className="mono">{verdict}</span>
          <span className={styles.srOnly}>{result.ok ? 'La prueba fue correcta' : 'La prueba falló'}</span>
        </span>
        {result.meta && <span className={`${styles.testMeta} mono`}>{result.meta}</span>}
      </div>

      {result.phases.length > 0 && (
        <div className={styles.phases}>
          <h3 className={styles.cardTitle}>Desglose</h3>
          {result.phases.map((p, i) => (
            <div key={`${p.label}-${i}`} className={styles.phase}>
              <span>{p.label}</span>
              <span aria-hidden="true" className={styles.track}>
                <span
                  className={`${styles.fill} ${i === result.phases.length - 1 ? styles.fillMain : ''}`}
                  style={{
                    left: `${(p.start_ms / total) * 100}%`,
                    width: `${Math.max(1.5, (p.ms / total) * 100)}%`,
                  }}
                />
              </span>
              <span className={`${styles.phaseValue} mono`}>{formatMs(p.ms)}</span>
            </div>
          ))}
        </div>
      )}

      {result.raw && (
        <div className={styles.phases}>
          <h3 className={styles.cardTitle}>Respuesta</h3>
          <pre className={`${styles.raw} mono`}>{result.raw}</pre>
        </div>
      )}
    </div>
  )
}
