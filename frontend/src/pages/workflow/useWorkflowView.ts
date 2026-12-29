import { useCallback, useLayoutEffect, useRef, useState, type RefObject } from 'react'
import type { WorkflowNode } from '@/api/workflow'
import { fitWorkflow, MAX_ZOOM, MIN_ZOOM, NODE_H, NODE_W } from './layout'

type Point = { x: number; y: number }
type View = Point & { zoom: number }
type Size = { width: number; height: number }

export function zoomView(view: View, value: number, anchor: Point): View {
  const zoom = Math.max(Math.min(view.zoom, MIN_ZOOM), Math.min(MAX_ZOOM, value))
  const x = anchor.x - (anchor.x - view.x) * zoom / view.zoom
  const y = anchor.y - (anchor.y - view.y) * zoom / view.zoom
  return { x, y, zoom }
}

export function boardPoint(view: View, point: Point) {
  return { x: (point.x - view.x) / view.zoom, y: (point.y - view.y) / view.zoom }
}

// On a phone, start at a readable scale near the entrance. The fit control
// can still show an overview of the full workflow.
export function initialView(nodes: WorkflowNode[], heights: Record<string, number>, size: Size) {
  const fit = fitWorkflow(nodes, heights, size)
  const start = nodes.find(node => node.slug === 'start') ?? nodes[0]
  if (!start?.position || fit.zoom >= .65) return fit
  const zoom = size.width < 540 ? .86 : .75
  const top = Math.min(...nodes.map(node => node.position?.y ?? 0))
  const bottom = Math.max(...nodes.map(node => (node.position?.y ?? 0) + (heights[node.id] || NODE_H)))
  const midY = (bottom - top) * zoom < size.height - 48
    ? (top + bottom) / 2 : start.position.y + (heights[start.id] || NODE_H) / 2
  return {
    x: Math.min(48, (size.width - NODE_W * zoom) / 2) - start.position.x * zoom,
    y: size.height / 2 - midY * zoom,
    zoom,
  }
}

// Track the untransformed size of the board and cards. Camera changes never
// become part of a saved graph or change a node's workflow coordinates.
export function useWorkflowView(nodes: WorkflowNode[], focus: string | null, follow: string | undefined,
  reveal: { id: string; explicit: boolean } | null, moving: RefObject<boolean>, pauseFollow: () => void) {
  const viewport = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState<Size>({ width: 0, height: 0 })
  const [heights, setHeights] = useState<Record<string, number>>({})
  const [camera, setCamera] = useState<View | 'fit'>()
  const view = camera === 'fit' ? fitWorkflow(nodes, heights, size) : camera ?? initialView(nodes, heights, size)
  const center = { x: size.width / 2, y: size.height / 2 }
  const live = useRef({ view, pauseFollow })
  useLayoutEffect(() => { live.current = { view, pauseFollow } })

  useLayoutEffect(() => {
    const canvas = viewport.current!
    const resize = new ResizeObserver(() => setSize({ width: canvas.clientWidth, height: canvas.clientHeight }))
    resize.observe(canvas)
    function wheel(event: WheelEvent) {
      if (event.target instanceof Element && event.target.closest('.wf-context-menu')) return
      event.preventDefault()
      if (moving.current) return
      const { view: v, pauseFollow } = live.current
      pauseFollow()
      const rect = canvas.getBoundingClientRect()
      const wheelZoom = event.ctrlKey || event.metaKey || event.deltaMode !== 0 || (!event.deltaX && Math.abs(event.deltaY) >= 80)
      const next = wheelZoom ? zoomView(v, v.zoom * Math.exp(-Math.sign(event.deltaY) * .12),
        { x: event.clientX - rect.left, y: event.clientY - rect.top })
        : { ...v, x: v.x - event.deltaX, y: v.y - event.deltaY }
      live.current.view = next
      setCamera(next)
    }
    canvas.addEventListener('wheel', wheel, { passive: false })
    return () => {
      resize.disconnect()
      canvas.removeEventListener('wheel', wheel)
    }
  }, [moving])

  const callbacks = useRef(new Map<string, (el: HTMLDivElement | null) => void>())
  const nodeRef = useCallback((id: string) => {
    let ref = callbacks.current.get(id)
    if (!ref) {
      let observer: ResizeObserver | undefined
      ref = el => {
        observer?.disconnect()
        if (!el) {
          callbacks.current.delete(id)
          return
        }
        const measure = () => {
          const height = el.offsetHeight
          if (height) setHeights(prev => prev[id] === height ? prev : { ...prev, [id]: height })
        }
        measure()
        observer = new ResizeObserver(measure)
        observer.observe(el)
      }
      callbacks.current.set(id, ref)
    }
    return ref
  }, [])

  const previous = useRef('')
  const lastReveal = useRef(reveal)
  useLayoutEffect(() => {
    const id = reveal?.id ?? follow ?? focus
    const node = nodes.find(n => n.id === id)
    if (!node?.position || !size.width || !size.height || moving.current || (camera === 'fit' && !reveal && !follow)) {
      previous.current = ''
      return
    }
    const key = [node.id, size.width, size.height, follow].join('/')
    if (previous.current === key && (!reveal || reveal === lastReveal.current)) return
    lastReveal.current = reveal
    previous.current = key
    const { x, y } = node.position
    const h = heights[node.id] || NODE_H
    const left = view.x + x * view.zoom
    const top = view.y + y * view.zoom
    const visible = left >= 8 && top >= 8 && left + NODE_W * view.zoom <= size.width - 8 && top + h * view.zoom <= size.height - 8
    if (visible && !reveal?.explicit) return
    const zoom = reveal?.explicit ? Math.max(.9, view.zoom) : view.zoom
    setCamera({ zoom, x: center.x - (x + NODE_W / 2) * zoom, y: center.y - (y + h / 2) * zoom })
  }, [size, nodes, focus, follow, reveal, heights, moving, view, center.x, center.y, camera])

  function zoomTo(zoom: number) {
    pauseFollow()
    setCamera(zoomView(view, zoom, center))
  }
  return { viewport, view, center, heights, nodeRef, zoomTo, setCamera }
}
