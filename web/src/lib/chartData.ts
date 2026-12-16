import type uPlot from 'uplot'

export type ChartSeries = { label: string; values: number[]; color: string; fill?: string }

/** Alinea los datos para uPlot: donde falta una muestra se inserta un null, que corta la línea. */
export function toData(t: number[], series: ChartSeries[], step: number): uPlot.AlignedData {
  const xs: number[] = []
  const cols: (number | null)[][] = series.map(() => [])
  t.forEach((x, i) => {
    if (i > 0 && x - t[i - 1] > step * 2.5) {
      xs.push(t[i - 1] + step)
      cols.forEach((c) => c.push(null))
    }
    xs.push(x)
    series.forEach((s, k) => cols[k].push(s.values[i]))
  })
  return [xs, ...cols] as uPlot.AlignedData
}
