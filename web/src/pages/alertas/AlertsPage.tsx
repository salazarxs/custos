import { useState } from 'react'
import { useBreaker, useSaveBreaker, type Breaker } from '../../api/alerts'
import { useAction } from '../../auth/useAction'
import { t } from '../../i18n'
import shared from '../monitores/shared.module.css'
import styles from './AlertsPage.module.css'

const FIELDS = [
  { key: 'consecutive', label: 'alerts.consecutive', min: 0, max: 20 },
  { key: 'percent', label: 'alerts.percent', min: 0, max: 100 },
  { key: 'window', label: 'alerts.window', min: 5, max: 64 },
] as const

export function AlertsPage() {
  const breaker = useBreaker()
  return (
    <div className={styles.page}>
      <header>
        <h1 className={shared.title}>{t('nav.alerts')}</h1>
        <p className={shared.subtitle}>{t('alerts.subtitle')}</p>
      </header>
      <section className={shared.card} aria-labelledby="rules">
        <h2 id="rules" className={shared.cardTitle}>
          {t('alerts.rules')}
        </h2>
        {breaker.data ? (
          <BreakerForm initial={breaker.data} />
        ) : breaker.isError ? (
          <p role="alert" className={shared.error}>
            {t('alerts.loadError')}
          </p>
        ) : (
          <p className={shared.muted}>{t('common.loading')}</p>
        )}
      </section>
    </div>
  )
}

function BreakerForm({ initial }: { initial: Breaker }) {
  const save = useSaveBreaker()
  const [enabled, setEnabled] = useState(initial.enabled)
  // Texto mientras se edita: así un campo se puede vaciar sin que salte a 0.
  const [values, setValues] = useState({
    consecutive: String(initial.consecutive),
    percent: String(initial.percent),
    window: String(initial.window),
  })
  const [saved, setSaved] = useState(false)
  const action = useAction(async () => {
    await save.mutateAsync({
      enabled,
      consecutive: Number(values.consecutive),
      percent: Number(values.percent),
      window: Number(values.window),
    })
    setSaved(true)
  })

  return (
    <form className={styles.form} onSubmit={action.submit} onChange={() => setSaved(false)}>
      <div className={styles.head}>
        <div>
          <p className={styles.name}>{t('alerts.breaker')}</p>
          <p className={shared.subtitle}>{t('alerts.breakerHint')}</p>
        </div>
        <button
          type="button"
          role="switch"
          aria-checked={enabled}
          aria-label={t('alerts.breakerEnable')}
          className={styles.switch}
          onClick={() => {
            setEnabled(!enabled)
            setSaved(false)
          }}
        />
      </div>
      <div className={styles.fields}>
        {FIELDS.map((f) => (
          <label key={f.key} className={styles.field}>
            {t(f.label)}
            <input
              type="number"
              required
              min={f.min}
              max={f.max}
              className={`${styles.input} mono`}
              value={values[f.key]}
              onChange={(e) => setValues({ ...values, [f.key]: e.target.value })}
            />
          </label>
        ))}
      </div>
      {action.error && (
        <p role="alert" className={shared.error}>
          {action.error}
        </p>
      )}
      <div className={styles.actions}>
        <button type="submit" className={shared.primary} disabled={action.pending}>
          {t('alerts.save')}
        </button>
        <span role="status" className={shared.muted}>
          {saved ? t('alerts.saved') : ''}
        </span>
      </div>
    </form>
  )
}
