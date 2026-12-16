import { lang, setLang, t } from '../i18n'
import styles from './LangSwitch.module.css'

export function LangSwitch() {
  return (
    <div role="group" aria-label={t('lang.label')} className={styles.group}>
      {(['es', 'en'] as const).map((l) => (
        <button key={l} type="button" lang={l} className={styles.button} aria-pressed={lang === l} onClick={() => lang !== l && setLang(l)}>
          {l.toUpperCase()}
        </button>
      ))}
    </div>
  )
}
