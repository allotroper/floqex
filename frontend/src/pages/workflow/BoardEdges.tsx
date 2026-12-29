import { useMemo, type MouseEvent } from 'react'
import type { WorkflowEdge, WorkflowGraph, WorkflowNodePosition as Point, WorkflowRunNode } from '@/api/workflow'
import type { CanvasMenuAnchor } from '@/components/CanvasContextMenu'
import { previewWorkflowEdge, workflowEdgeRoutes } from './edgeGeometry'
import { NODE_H, NODE_W } from './layout'

export default function BoardEdges({ graph, heights, wire, traversed, hasFailure, onRemove, onMenu }: {
  graph: WorkflowGraph
  heights: Record<string, number>
  wire?: { id: string; to: Point }
  traversed: Map<WorkflowEdge, WorkflowRunNode['status']>
  hasFailure: (id: string) => boolean
  onRemove: (edge: WorkflowEdge) => void
  onMenu: (edge: WorkflowEdge, anchor: CanvasMenuAnchor) => void
}) {
  function openMenu(event: MouseEvent<SVGElement>, edge: WorkflowEdge) {
    event.preventDefault()
    event.stopPropagation()
    onMenu(edge, { x: event.clientX, y: event.clientY, origin: event.currentTarget })
  }
  const nodes = new Map(graph.nodes.map(node => [node.id, node]))
  const routes = useMemo(() => workflowEdgeRoutes(graph, heights), [graph, heights])
  const start = wire && nodes.get(wire.id)?.position
  const edges = graph.edges.flatMap(edge => {
    const source = nodes.get(edge.from_node_id)
    const target = nodes.get(edge.to_node_id)
    const route = routes.get(edge)
    if (!source || !target || !route) return []
    const intent = source.intent_matching?.find(item => item.node_id === target.id)?.intent
    const state = traversed.get(edge)
    const status = state === 'failed' && !hasFailure(target.id) ? undefined : state
    return [{ edge, source, target, ...route, intent, status, id: JSON.stringify([source.id, target.id]) }]
  })
  return <svg className="wf-edges-layer" overflow="visible">
    {edges.map(({ edge, source, target, d, intent, status, id }) =>
      <g key={id} data-progress={status}>
        <path d={d} className="wf-edge-path" />
        {status === 'running' && <path d={d} className="wf-edge-flow" />}
        <path d={d} className="wf-edge-hit" vectorEffect="non-scaling-stroke" tabIndex={0} role="button"
          onContextMenu={e => openMenu(e, edge)}
          aria-label={'移除从' + source.name + '到' + target.name + '的连线' + (intent ? '（' + intent + '）' : '')}
          onKeyDown={e => {
            if (['Enter', ' ', 'Delete', 'Backspace'].includes(e.key)) {
              e.preventDefault()
              e.stopPropagation()
              onRemove(edge)
            }
          }} onClick={() => onRemove(edge)}>
          <title>{source.name} → {target.name}{intent && ' · ' + intent} · 点击移除连线</title>
        </path>
      </g>)}
    {edges.map(({ edge, intent, label, id }) => {
      if (!intent) return null
      const characters = Array.from(intent)
      const shown = characters.length > 16 ? characters.slice(0, 15).join('') + '…' : intent
      const width = 16 + Array.from(shown).reduce((total, part) => total + (/^[\x00-\x7f]$/.test(part) ? 7 : 12), 0)
      return <g key={id} aria-hidden="true" pointerEvents="all" style={{ cursor: 'pointer' }}
        onContextMenu={e => openMenu(e, edge)}
        onPointerDown={e => e.stopPropagation()} onClick={() => onRemove(edge)}>
        <title>{intent} · 点击移除连线</title>
        <rect x={label.x - width / 2} y={label.y - 10} width={width} height="20" rx="5"
          fill="var(--color-surface)" stroke="var(--color-border-strong)" />
        <text x={label.x} y={label.y} dominantBaseline="central" textAnchor="middle" fontSize={11}
          style={{ stroke: 'none' }}>{shown}</text>
      </g>
    })}
    {wire && start && <path d={previewWorkflowEdge({
      x: start.x + NODE_W, y: start.y + (heights[wire.id] || NODE_H) / 2,
    }, wire.to)} className="wf-edge-preview" />}
  </svg>
}
