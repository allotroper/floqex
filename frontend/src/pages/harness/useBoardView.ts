import { useLayoutEffect, useRef, useState } from 'react'
import type { GraphNode, Point } from './graphLayout'

type View = Point & { scale: number }
const limit = (n: number) => Math.max(.08, Math.min(2, n))

function framed(nodes: GraphNode[], size: Point, fit: boolean): View {
  const left = Math.min(...nodes.map(n => n.x))
  const top = Math.min(...nodes.map(n => n.y))
  const w = Math.max(...nodes.map(n => n.x + n.w)) - left
  const h = Math.max(...nodes.map(n => n.y + n.h)) - top
  const scale = limit(Math.max(fit ? 0 : .72, Math.min(1, (size.x - 68) / w, (size.y - 94) / h)))
  return { scale, x: (size.x - w * scale) / 2 - left * scale, y: (size.y - h * scale) / 2 - top * scale }
}

// A single transform covers the grid, connections, and cards. The stored
// coordinates never include the viewport offset or the display scale.
export function useBoardView(nodes: GraphNode[], focusKey?: string) {
  const viewport = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState<Point>({ x: 0, y: 0 })
  const [camera, setCamera] = useState<View | 'fit'>()
  const view = typeof camera === 'object' ? camera : framed(nodes, size, camera === 'fit')
  const last = useRef('')
  const live = useRef(view)
  useLayoutEffect(() => { live.current = view })
  useLayoutEffect(() => {
    const el = viewport.current!
    const observe = new ResizeObserver(() => {
      setSize({ x: el.clientWidth, y: el.clientHeight })
    })
    observe.observe(el)
    const wheel = (event: WheelEvent) => {
      event.preventDefault()
      const v = live.current
      if (event.ctrlKey || event.metaKey || (!event.deltaX && Math.abs(event.deltaY) >= 80)) {
        const rect = el.getBoundingClientRect()
        zoom(v.scale * Math.exp(-Math.sign(event.deltaY) * .12), event.clientX - rect.left, event.clientY - rect.top)
      } else {
        const next = { ...v, x: v.x - event.deltaX, y: v.y - event.deltaY }
        live.current = next
        setCamera(next)
      }
    }
    el.addEventListener('wheel', wheel, { passive: false })
    return () => {
      observe.disconnect()
      el.removeEventListener('wheel', wheel)
    }
  }, [])
  useLayoutEffect(() => {
    if (!size.x || !size.y || !focusKey || camera === 'fit') return
    const target = nodes.find(n => n.key === focusKey)
    const key = focusKey + '/' + size.x + '/' + size.y
    if (!target || key === last.current) return
    last.current = key
    const x = view.x + target.x * view.scale
    const y = view.y + target.y * view.scale
    if (x < 0 || x + target.w * view.scale > size.x || y < 0 || y + target.h * view.scale > size.y) {
      setCamera({ scale: view.scale, x: size.x / 2 - (target.x + target.w / 2) * view.scale,
        y: size.y / 2 - (target.y + target.h / 2) * view.scale })
    }
  })
  function zoom(value: number, x = size.x / 2, y = size.y / 2) {
    const v = live.current
    const scale = limit(value)
    const next = { x: x - (x - v.x) * scale / v.scale, y: y - (y - v.y) * scale / v.scale, scale }
    live.current = next
    setCamera(next)
  }
  function boardPoint(p: { clientX: number; clientY: number }) {
    const rect = viewport.current!.getBoundingClientRect()
    const x = p.clientX - rect.left
    const y = p.clientY - rect.top
    return { x: (x - view.x) / view.scale, y: (y - view.y) / view.scale,
      inside: x >= 0 && x <= rect.width && y >= 0 && y <= rect.height }
  }
  return { viewport, view, setCamera, zoom, boardPoint }
}
