import { useEffect, useRef } from 'react'
import uPlot from 'uplot'
import 'uplot/dist/uPlot.min.css'
import type { LatencyPoint } from '../api/monitors'
import { formatMs } from '../lib/format'
import { t } from '../i18n'

const HEIGHT = 240
const BUCKET_S = 15 * 60

// El canvas no lee variables CSS: son los mismos valores de tokens.css.
const ACCENT = '#7ab8ff'
const MUTED = '#85858b'
const GRID = 'rgba(237, 237, 237, 0.06)'
const DOWN_SHADE = 'rgba(229, 72, 77, 0.10)'

function toData(points: LatencyPoint[]): uPlot.AlignedData {
  return [points.map((p) => Date.parse(p.t) / 1000), points.map((p) => p.ms)]
}

function options(width: number, points: LatencyPoint[]): uPlot.Options {
  return {
    width,
    height: HEIGHT,
    legend: { show: false },
    cursor: { show: false },
    select: { show: false, left: 0, top: 0, width: 0, height: 0 },
    padding: [8, 8, 0, 0],
    scales: {
      y: { range: (_u, _min, max) => [0, Math.max(4, Math.ceil((max * 1.25) / 2) * 2)] },
    },
    axes: [
      { stroke: MUTED, grid: { stroke: GRID, width: 1 }, ticks: { show: false }, font: '11px "IBM Plex Mono", monospace' },
      {
        stroke: MUTED,
        grid: { stroke: GRID, width: 1 },
        ticks: { show: false },
        font: '11px "IBM Plex Mono", monospace',
        size: 56,
        values: (_u, ticks) => ticks.map((v) => formatMs(v)),
      },
    ],
    series: [
      {},
      {
        stroke: ACCENT,
        width: 1.5,
        fill: 'rgba(122, 184, 255, 0.12)',
        spanGaps: false,
        points: { show: false },
      },
    ],
    hooks: {
      // Los tramos en que el servicio estaba caído se pintan de rojo tenue, detrás de la línea.
      drawClear: [
        (u) => {
          const { ctx } = u
          const { left, top, width, height } = u.bbox
          ctx.save()
          ctx.beginPath()
          ctx.rect(left, top, width, height)
          ctx.clip()
          ctx.fillStyle = DOWN_SHADE
          for (const p of points) {
            if (!p.down) continue
            const x0 = u.valToPos(Date.parse(p.t) / 1000, 'x', true)
            const x1 = u.valToPos(Date.parse(p.t) / 1000 + BUCKET_S, 'x', true)
            ctx.fillRect(x0, top, Math.max(x1 - x0, 1), height)
          }
          ctx.restore()
        },
      ],
    },
  }
}

/** Serie de tiempo de respuesta (uPlot). Se ajusta al ancho del contenedor. */
export function LatencyChart({ points }: { points: LatencyPoint[] }) {
  const host = useRef<HTMLDivElement>(null)
  const plot = useRef<uPlot | null>(null)

  // El gráfico se crea una vez y se redibuja cuando llegan puntos nuevos o cambia el ancho.
  useEffect(() => {
    const el = host.current
    if (!el) return
    const chart = new uPlot(options(el.clientWidth || 600, points), toData(points), el)
    plot.current = chart

    const observer = new ResizeObserver(() => {
      if (el.clientWidth > 0) chart.setSize({ width: el.clientWidth, height: HEIGHT })
    })
    observer.observe(el)
    return () => {
      observer.disconnect()
      chart.destroy()
      plot.current = null
    }
  }, [points])

  return <div ref={host} role="img" aria-label={t('chart.latencyLabel')} style={{ minHeight: HEIGHT }} />
}
