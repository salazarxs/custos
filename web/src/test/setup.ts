import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach } from 'vitest'

// Los tests afirman textos en español; se fija antes de que se importe i18n.
localStorage.setItem('custos.lang', 'es')

afterEach(() => {
  cleanup()
})
