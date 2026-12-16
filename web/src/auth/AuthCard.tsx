import { useId, type InputHTMLAttributes, type ReactNode } from 'react'
import { BrandIcon } from '../components/icons'
import styles from './AuthCard.module.css'
import { LangSwitch } from '../components/LangSwitch'
import { t } from '../i18n'

/** Tarjeta centrada sobre el fondo de la página: marco común de login, configuración inicial y avisos. */
export function AuthCard({ title, description, children }: { title: string; description?: string; children?: ReactNode }) {
  return (
    <div className={styles.page}>
      <div className={styles.card}>
        <div className={styles.brand}>
          <BrandIcon />
          Custos
        </div>
        <h1 className={styles.title}>{title}</h1>
        {description && <p className={styles.description}>{description}</p>}
        {children}
        <LangSwitch />
      </div>
    </div>
  )
}

export function Field({ label, ...input }: { label: string } & InputHTMLAttributes<HTMLInputElement>) {
  const id = useId()
  return (
    <div className={styles.field}>
      <label htmlFor={id} className={styles.label}>
        {label}
      </label>
      <input id={id} className={styles.input} {...input} />
    </div>
  )
}

export function FormError({ children }: { children: ReactNode }) {
  return (
    <p role="alert" className={styles.error}>
      {children}
    </p>
  )
}

export function SubmitButton({ pending, children }: { pending: boolean; children: ReactNode }) {
  return (
    <button type="submit" className={styles.button} disabled={pending} aria-busy={pending}>
      {children}
    </button>
  )
}

export function Loading() {
  return (
    <div className={styles.page}>
      <p className={styles.description}>{t('common.loading')}</p>
    </div>
  )
}

export const formClass = styles.form
export const buttonClass = styles.button
