import { t } from '../../i18n'
import styles from './LogsPage.module.css'

export type LogTab = 'live' | 'access'

/** Conmutador de vistas; son botones con aria-pressed, como el resto de selectores del panel. */
export function LogTabs({ tab, onChange }: { tab: LogTab; onChange: (tab: LogTab) => void }) {
  return (
    <div role="group" aria-label={t('logs.view')} className={`${styles.levels} ${styles.tabs}`}>
      {(['live', 'access'] as const).map((id) => (
        <button key={id} type="button" aria-pressed={tab === id} onClick={() => onChange(id)}>
          {t(id === 'live' ? 'logs.tabLive' : 'logs.tabAccess')}
        </button>
      ))}
    </div>
  )
}
