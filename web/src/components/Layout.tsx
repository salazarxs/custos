import { Outlet } from 'react-router-dom'
import { useReloadOnUpdate } from '../lib/useReloadOnUpdate'
import { Sidebar } from './Sidebar'
import styles from './Layout.module.css'

export function Layout() {
  useReloadOnUpdate()
  return (
    <div className={styles.root}>
      <Sidebar />
      <main className={styles.main}>
        <Outlet />
      </main>
    </div>
  )
}
