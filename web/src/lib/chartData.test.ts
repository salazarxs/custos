import { describe, expect, it } from 'vitest'
import { toData } from './chartData'

const series = [{ label: 'CPU', values: [1, 2, 3, 4], color: '#fff' }]

describe('toData', () => {
  it('con muestras seguidas no cambia nada', () => {
    expect(toData([0, 10, 20, 30], series, 10)).toEqual([[0, 10, 20, 30], [1, 2, 3, 4]])
  })

  it('inserta un null donde faltan muestras para que la línea se corte', () => {
    // Faltan las muestras de 20 s a 90 s (el servicio estuvo apagado).
    expect(toData([0, 10, 100, 110], series, 10)).toEqual([[0, 10, 20, 100, 110], [1, 2, null, 3, 4]])
  })

  it('tolera un pequeño retraso entre muestras sin cortar la línea', () => {
    expect(toData([0, 10, 33, 43], series, 10)[0]).toEqual([0, 10, 33, 43])
  })

  it('alinea varias series con el mismo hueco', () => {
    const two = [...series, { label: 'Mem', values: [5, 6, 7, 8], color: '#000' }]
    expect(toData([0, 10, 100, 110], two, 10)).toEqual([[0, 10, 20, 100, 110], [1, 2, null, 3, 4], [5, 6, null, 7, 8]])
  })

  it('sin datos devuelve columnas vacías', () => {
    expect(toData([], series, 10)).toEqual([[], []])
  })
})
