import { Route, Routes } from 'react-router-dom'
import { AuthGate } from './auth/AuthGate'
import { Layout } from './components/Layout'
import { NotFound, Placeholder } from './pages/Placeholder'

export function App() {
  return (
    <AuthGate>
      <Routes>
        <Route element={<Layout />}>
          <Route index element={<Placeholder title="Resumen" />} />
          <Route path="monitores" element={<Placeholder title="Monitores" />} />
          <Route path="metricas" element={<Placeholder title="Métricas" />} />
          <Route path="logs" element={<Placeholder title="Logs en vivo" />} />
          <Route path="alertas" element={<Placeholder title="Alertas" />} />
          <Route path="estado" element={<Placeholder title="Página de estado" />} />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </AuthGate>
  )
}
