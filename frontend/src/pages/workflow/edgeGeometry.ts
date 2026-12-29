import type { WorkflowEdge, WorkflowGraph, WorkflowNodePosition as Point } from '@/api/workflow'
import { NODE_H, NODE_W } from './layout'

type Card = { left: number; right: number; top: number; bottom: number }
type Lane = { left: number; right: number; y: number }
type Route = { d: string; label: Point }

const turn = 16
const gutter = 24
const labelSpacing = 32
const clearance = 7

function cubic(from: Point, to: Point): Route {
  const tangent = Math.max(14, (to.x - from.x) / 2)
  return {
    d: `M${from.x},${from.y} C${from.x + tangent},${from.y} ${to.x - tangent},${to.y} ${to.x},${to.y}`,
    label: { x: (from.x + to.x) / 2, y: (from.y + to.y) / 2 },
  }
}

export function previewWorkflowEdge(from: Point, to: Point) {
  return cubic(from, to).d
}

function roundedPath(points: Point[]) {
  const vertices = points.filter((point, i) =>
    !i || point.x !== points[i - 1].x || point.y !== points[i - 1].y)
  const [first] = vertices
  let d = `M${first.x},${first.y}`
  function approach(from: Point, next: Point, radius: number) {
    return { x: from.x + Math.sign(next.x - from.x) * radius, y: from.y + Math.sign(next.y - from.y) * radius }
  }
  for (let i = 1; i < vertices.length - 1; i++) {
    const point = vertices[i], before = vertices[i - 1], after = vertices[i + 1]
    const radius = Math.min(10, (Math.abs(before.x - point.x) + Math.abs(before.y - point.y)) / 2,
      (Math.abs(after.x - point.x) + Math.abs(after.y - point.y)) / 2)
    const entry = approach(point, before, radius), exit = approach(point, after, radius)
    d += ` L${entry.x},${entry.y} Q${point.x},${point.y} ${exit.x},${exit.y}`
  }
  const last = vertices[vertices.length - 1]
  return d + ` L${last.x},${last.y}`
}

export function workflowEdgeRoutes(graph: WorkflowGraph, heights: Record<string, number>) {
  const cards = new Map<string, Card>()
  for (const { id, position } of graph.nodes) {
    if (!position) continue
    cards.set(id, {
      left: position.x, right: position.x + NODE_W, top: position.y, bottom: position.y + (heights[id] || NODE_H),
    })
  }
  const entries = graph.edges.flatMap(edge => {
    const source = cards.get(edge.from_node_id), target = cards.get(edge.to_node_id)
    return source && target ? [{ edge, source, target }] : []
  })
  const boxes = [...cards.values()]
  const routes = new Map<WorkflowEdge, Route>()
  const lanes: Lane[] = []
  // For folded branches, reserve the first lane for the longest return. The
  // shorter branch can peel off closer to the target row without crossing it.
  const ordered = [...entries].sort((a, b) =>
    (b.source.right - b.target.left) - (a.source.right - a.target.left))
  for (const { edge, source, target } of ordered) {
    const from = { x: source.right, y: (source.top + source.bottom) / 2 }
    const to = { x: target.left, y: (target.top + target.bottom) / 2 }
    const top = Math.min(from.y, to.y), bottom = Math.max(from.y, to.y)
    const blocked = boxes.some(card => card !== source && card !== target &&
      card.right + clearance > from.x && card.left - clearance < to.x &&
      card.bottom + clearance > top && card.top - clearance < bottom)
    const fold = from.x > to.x
    if (!fold && !blocked) {
      routes.set(edge, cubic(from, to))
      continue
    }

    const out = from.x + turn, inbound = to.x - turn
    const left = Math.min(out, inbound), right = Math.max(out, inbound)
    const descending = to.y >= from.y
    const betweenRows = descending ? source.bottom < target.top : target.bottom < source.top
    const preferred = fold && betweenRows
      ? descending ? (source.bottom + target.top) / 2 : (target.bottom + source.top) / 2
      : (from.y + to.y) / 2
    const horizontalCards = boxes.filter(card => card.right + clearance > left && card.left - clearance < right)
    const candidates = [preferred]
    for (const card of horizontalCards) candidates.push(card.top - gutter, card.bottom + gutter)
    const overlaps = lanes.filter(lane => lane.right > left && lane.left < right)
    for (const lane of overlaps) candidates.push(lane.y - labelSpacing, lane.y + labelSpacing)
    candidates.sort((a, b) => Math.abs(a - preferred) - Math.abs(b - preferred) ||
      (fold && descending ? b - a : a - b))

    const verticalClear = (x: number, start: number, end: number, own: Card) => boxes.every(card =>
      card === own || x <= card.left - clearance || x >= card.right + clearance ||
      Math.max(start, end) <= card.top - clearance || Math.min(start, end) >= card.bottom + clearance)
    const free = candidates.filter(y => horizontalCards.every(card => y <= card.top - clearance || y >= card.bottom + clearance) &&
      verticalClear(out, from.y, y, source) && verticalClear(inbound, to.y, y, target))
    const y = free.find(y => overlaps.every(lane => Math.abs(lane.y - y) >= labelSpacing)) ?? free[0]
    if (y === undefined) {
      routes.set(edge, cubic(from, to))
      continue
    }
    lanes.push({ left, right, y })
    routes.set(edge, {
      d: roundedPath([from, { x: out, y: from.y }, { x: out, y }, { x: inbound, y }, { x: inbound, y: to.y }, to]),
      label: { x: (left + right) / 2, y },
    })
  }
  return routes
}
