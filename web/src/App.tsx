import { Route, Routes } from 'react-router-dom'
import { AuthGate } from './auth/AuthGate'
import { AlertsPage } from './pages/alertas/AlertsPage'
import { Layout } from './components/Layout'
import { LogsPage } from './pages/logs/LogsPage'
import { MonitorFormPage } from './pages/monitores/MonitorForm'
import { MetricsPage } from './pages/metricas/MetricsPage'
import { MonitorsPage } from './pages/monitores/MonitorsPage'
import { NotFound, Placeholder } from './pages/Placeholder'
import { t } from './i18n'

export function App() {
  return (
    <AuthGate>
      <Routes>
        <Route element={<Layout />}>
          <Route index element={<Placeholder title={t('nav.summary')} />} />
          <Route path="monitores" element={<MonitorsPage />} />
          <Route path="monitores/nuevo" element={<MonitorFormPage />} />
          <Route path="monitores/:id" element={<MonitorsPage />} />
          <Route path="monitores/:id/editar" element={<MonitorFormPage />} />
          <Route path="metricas" element={<MetricsPage />} />
          <Route path="logs" element={<LogsPage />} />
          <Route path="alertas" element={<AlertsPage />} />
          <Route path="estado" element={<Placeholder title={t('nav.status')} />} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </AuthGate>
  )
}
