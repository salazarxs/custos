import { useEffect, useRef } from 'react'
import uPlot from 'uplot'
import 'uplot/dist/uPlot.min.css'
import { toData, type ChartSeries } from '../lib/chartData'
import styles from './MetricChart.module.css'
import { locale, t } from '../i18n'

// El canvas no lee variables CSS: son los mismos valores de tokens.css.
const MUTED = '#85858b'
const GRID = 'rgba(237, 237, 237, 0.06)'
const WARN = '#d6a24a'
const FONT = '11px "IBM Plex Mono", monospace'

type Props = {
  /** Segundos Unix, en orden. */
  t: number[]
  /** Separación esperada entre puntos: si falta más, se deja un hueco en vez de unir la línea. */
  step: number
  series: ChartSeries[]
  format: (v: number) => string
  /** Máximo fijo del eje Y (100 para un porcentaje); sin él se ajusta a los datos. */
  yMax?: number
  /** Línea punteada de aviso, por ejemplo el límite de memoria de un contenedor. */
  limit?: number
  /** Texto sobre la línea de aviso. */
  limitLabel?: string
  height?: number
  /** Con false no hay leyenda ni cursor (gráficos pequeños). */
  interactive?: boolean
  label: string
}

const dayMonth = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short' })
const hhmm = new Intl.DateTimeFormat(locale, { hour: '2-digit', minute: '2-digit', hour12: false })
const full = new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false })

function options(p: Props, width: number): uPlot.Options {
  const height = p.height ?? 300
  const interactive = p.interactive ?? true
  return {
    width,
    height,
    legend: { show: interactive, live: interactive },
    cursor: interactive ? { drag: { x: false, y: false }, points: { size: 6 } } : { show: false },
    select: { show: false, left: 0, top: 0, width: 0, height: 0 },
    padding: [8, 8, 0, 0],
    scales: {
      y: {
        range: (_u, _min, max) => {
          if (p.yMax !== undefined) return [0, p.yMax]
          const top = p.limit ? p.limit / 0.9 : max * 1.25
          return [0, Math.max(top, 1e-9)]
        },
      },
    },
    axes: [
      {
        stroke: MUTED,
        grid: { stroke: GRID, width: 1 },
        ticks: { show: false },
        font: FONT,
        values: (u, ticks) => {
          const span = (u.scales.x.max ?? 0) - (u.scales.x.min ?? 0)
          return ticks.map((v) => (span > 36 * 3600 ? dayMonth.format(v * 1000) : hhmm.format(v * 1000)))
        },
      },
      {
        stroke: MUTED,
        grid: { stroke: GRID, width: 1 },
        ticks: { show: false },
        font: FONT,
        size: 64,
        values: (_u, ticks) => ticks.map((v) => p.format(v)),
      },
    ],
    series: [
      { label: t('chart.time'), value: (_u, v) => (v == null ? '—' : full.format(v * 1000)) },
      ...p.series.map((s) => ({
        label: s.label,
        stroke: s.color,
        width: 1.75,
        fill: s.fill,
        spanGaps: false,
        points: { show: false },
        value: (_u: uPlot, v: number | null) => (v == null ? '—' : p.format(v)),
      })),
    ],
    hooks: {
      draw: [
        (u) => {
          if (!p.limit) return
          const y = u.valToPos(p.limit, 'y', true)
          const { left, width } = u.bbox
          const { ctx } = u
          ctx.save()
          ctx.strokeStyle = WARN
          ctx.lineWidth = 1
          ctx.setLineDash([4, 4])
          ctx.beginPath()
          ctx.moveTo(left, y)
          ctx.lineTo(left + width, y)
          ctx.stroke()
          if (p.limitLabel) {
            // El canvas trabaja en píxeles del dispositivo.
            ctx.font = `${11 * uPlot.pxRatio}px "IBM Plex Mono", monospace`
            ctx.fillStyle = WARN
            ctx.textAlign = 'right'
            ctx.textBaseline = 'bottom'
            ctx.fillText(p.limitLabel, left + width, y - 4 * uPlot.pxRatio)
          }
          ctx.restore()
        },
      ],
    },
  }
}

/** Serie de tiempo con uPlot que se ajusta al ancho de su contenedor y se actualiza sin recrearse. */
export function MetricChart(props: Props) {
  const host = useRef<HTMLDivElement>(null)
  const plot = useRef<uPlot | null>(null)
  const latest = useRef(props)
  latest.current = props
  const lastData = useRef<{ t: number[]; values: number[][] } | null>(null)

  // El gráfico se recrea solo si cambia su estructura; los datos nuevos entran con setData.
  const structure = JSON.stringify([props.series.map((s) => [s.label, s.color, s.fill]), props.step, props.yMax, props.limit, props.limitLabel, props.height, props.interactive])
  useEffect(() => {
    const el = host.current
    if (!el) return
    const p = latest.current
    const chart = new uPlot(options(p, el.clientWidth || 600), toData(p.t, p.series, p.step), el)
    plot.current = chart
    lastData.current = { t: p.t, values: p.series.map((s) => s.values) }

    const observer = new ResizeObserver(() => {
      if (el.clientWidth > 0) chart.setSize({ width: el.clientWidth, height: latest.current.height ?? 300 })
    })
    observer.observe(el)
    return () => {
      observer.disconnect()
      chart.destroy()
      plot.current = null
      lastData.current = null
    }
  }, [structure])

  // Sin lista de dependencias a propósito: se compara por identidad y solo se redibuja si los arrays cambiaron.
  useEffect(() => {
    const prev = lastData.current
    const values = props.series.map((s) => s.values)
    if (!plot.current || (prev && prev.t === props.t && prev.values.length === values.length && prev.values.every((v, i) => v === values[i]))) return
    plot.current.setData(toData(props.t, props.series, props.step))
    lastData.current = { t: props.t, values }
  })

  return (
    <div
      ref={host}
      role="img"
      aria-label={props.label}
      className={styles.chart}
      style={{ minHeight: props.height ?? 300 }}
    />
  )
}
