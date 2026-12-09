import react from '@vitejs/plugin-react'
import { defineConfig } from 'vitest/config'

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    // Forma de objeto y sin changeOrigin, a propósito: la forma abreviada ('/api': 'http://…') equivale
    // a changeOrigin: true y cambia el Host a localhost:8420. El navegador manda Origin = localhost:5173,
    // y la API rechaza los POST cuyo Origin no coincide con el Host (403 en todos los POST en desarrollo).
    proxy: { '/api': { target: 'http://localhost:8420' } },
  },
  test: {
    environment: 'jsdom',
    setupFiles: ['./src/test/setup.ts'],
  },
})
