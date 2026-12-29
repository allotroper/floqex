import { workflowAttachmentDependencies, type WorkflowGraph, type WorkflowNode, type WorkflowNodePosition } from '@/api/workflow'

export const NODE_W = 232
export const NODE_H = 96
export const GRID_SIZE = 20
export const MIN_ZOOM = 0.25
export const MAX_ZOOM = 2

const origin = 40
const columnWidth = 340
const rowGap = 44
const componentGap = 100
const viewportPadding = 44
const placementGap = 20

type Heights = Readonly<Record<string, number>>
type Viewport = { width: number; height: number }

function nodeHeight(node: WorkflowNode, heights: Heights) {
  const measured = heights[node.id]
  return Number.isFinite(measured) && measured > 0 ? measured : NODE_H
}

function snap(value: number) {
  return Math.round(value / GRID_SIZE) * GRID_SIZE
}

export function arrangeWorkflow(graph: WorkflowGraph, heights: Heights): WorkflowGraph {
  const parents = new Map(graph.nodes.map(node => [node.id, new Set<string>()]))
  const children = new Map(graph.nodes.map(node => [node.id, new Set<string>()]))
  const start = graph.nodes.find(node => node.slug === 'start')
  const ordered = start ? [start, ...graph.nodes.filter(node => node !== start)] : graph.nodes
  const order = new Map(ordered.map((node, i) => [node.id, i]))
  const byId = new Map(ordered.map(node => [node.id, node]))
  for (const { from_node_id: from, to_node_id: to } of [...graph.edges, ...workflowAttachmentDependencies(graph)]) {
    if (from === to || to === start?.id || !byId.has(from) || !byId.has(to)) continue
    children.get(from)!.add(to)
    parents.get(to)!.add(from)
  }

  const positions = new Map<string, WorkflowNodePosition>()
  const visited = new Set<string>()
  const isolated: WorkflowNode[] = []
  let top = origin
  for (const { id } of ordered) {
    if (visited.has(id)) continue
    const component = new Set([id])
    for (const member of component) {
      visited.add(member)
      for (const neighbor of parents.get(member)!) component.add(neighbor)
      for (const neighbor of children.get(member)!) component.add(neighbor)
    }
    if (component.size === 1 && id !== start?.id) {
      isolated.push(byId.get(id)!)
      continue
    }
    const members = [...component].sort((a, b) => order.get(a)! - order.get(b)!)
    const remaining = new Set(members)
    const counts = new Map(members.map(member => [member, parents.get(member)!.size]))
    const ready = members.filter(member => !counts.get(member))
    const columns: string[][] = []
    const ranks = new Map<string, number>()

    // Longest-path ranks put each join after all of its inputs. If a draft
    // contains a cycle, place the first remaining node using its placed inputs.
    let next = 0
    while (remaining.size) {
      const member = next < ready.length ? ready[next++] : remaining.values().next().value!
      remaining.delete(member)
      let rank = 0
      for (const parent of parents.get(member)!) {
        rank = Math.max(rank, (ranks.get(parent) ?? -1) + 1)
      }
      ranks.set(member, rank)
      const column = columns[rank] ??= []
      column.push(member)
      for (const child of children.get(member)!) {
        const count = counts.get(child)! - 1
        counts.set(child, count)
        if (count === 0 && remaining.has(child)) ready.push(child)
      }
    }

    const columnHeights = columns.map(column =>
      column.reduce((sum, member) => sum + nodeHeight(byId.get(member)!, heights), 0) + rowGap * (column.length - 1))
    const tallest = Math.max(...columnHeights)
    columns.forEach((column, rank) => {
      const parentCenters = new Map(column.map(member => {
        const centers: number[] = []
        for (const parent of parents.get(member)!) {
          const pos = positions.get(parent)
          if (pos) centers.push(pos.y + nodeHeight(byId.get(parent)!, heights) / 2)
        }
        return [member, centers.length ? centers.reduce((sum, y) => sum + y, 0) / centers.length : top + tallest / 2]
      }))
      column.sort((a, b) => parentCenters.get(a)! - parentCenters.get(b)! || order.get(a)! - order.get(b)!)
      let y = top + (tallest - columnHeights[rank]) / 2
      for (const member of column) {
        positions.set(member, { x: origin + rank * columnWidth, y: Math.round(y) })
        y += nodeHeight(byId.get(member)!, heights) + rowGap
      }
    })
    top += tallest + componentGap
  }

  const isolatedColumns = 4
  for (let offset = 0; offset < isolated.length; offset += isolatedColumns) {
    const row = isolated.slice(offset, offset + isolatedColumns)
    row.forEach((node, i) => positions.set(node.id, { x: origin + i * columnWidth, y: Math.round(top) }))
    top += Math.max(...row.map(node => nodeHeight(node, heights))) + rowGap
  }

  let changed = false
  const nodes = graph.nodes.map(node => {
    const position = positions.get(node.id)!
    if (position.x === node.position?.x && position.y === node.position.y) return node
    changed = true
    return { ...node, position }
  })
  return changed ? { ...graph, nodes } : graph
}

export function fitWorkflow(nodes: readonly WorkflowNode[], heights: Heights, viewport: Viewport) {
  if (!nodes.length || viewport.width <= 0 || viewport.height <= 0) {
    return { x: viewportPadding, y: viewportPadding, zoom: 1 }
  }

  let left = Infinity, top = Infinity, right = -Infinity, bottom = -Infinity
  for (const node of nodes) {
    const { x = 0, y = 0 } = node.position ?? {}
    left = Math.min(left, x)
    top = Math.min(top, y)
    right = Math.max(right, x + NODE_W)
    bottom = Math.max(bottom, y + nodeHeight(node, heights))
  }
  const horizontalPadding = Math.min(viewportPadding, viewport.width / 8)
  const verticalPadding = Math.min(viewportPadding, viewport.height / 8)
  // A full overview can be smaller than the manual zoom limit on a phone.
  const zoom = Math.min(1,
    (viewport.width - horizontalPadding * 2) / (right - left),
    (viewport.height - verticalPadding * 2) / (bottom - top),
  )
  return {
    x: (viewport.width - (right - left) * zoom) / 2 - left * zoom,
    y: (viewport.height - (bottom - top) * zoom) / 2 - top * zoom,
    zoom,
  }
}

export function workflowNodePosition(nodes: readonly WorkflowNode[], heights: Heights, center: WorkflowNodePosition): WorkflowNodePosition {
  const ideal = { x: snap(center.x - NODE_W / 2), y: snap(center.y - NODE_H / 2) }
  const boxes = nodes.map(node => {
    const { x = 0, y = 0 } = node.position ?? {}
    return { x, y, right: x + NODE_W, bottom: y + nodeHeight(node, heights) }
  })
  function free({ x, y }: WorkflowNodePosition) {
    return boxes.every(box => x >= box.right + placementGap || box.x >= x + NODE_W + placementGap ||
      y >= box.bottom + placementGap || box.y >= y + NODE_H + placementGap)
  }

  if (free(ideal)) return ideal

  // Test the free space on either side of each existing card. Include a
  // position below the whole graph so even crowded boards can accept a card.
  const before = (value: number) => Math.floor(value / GRID_SIZE) * GRID_SIZE
  const after = (value: number) => Math.ceil(value / GRID_SIZE) * GRID_SIZE
  const options: WorkflowNodePosition[] = []
  let bottom = -Infinity
  for (const box of boxes) {
    options.push(
      { x: ideal.x, y: before(box.y - NODE_H - placementGap) },
      { x: ideal.x, y: after(box.bottom + placementGap) },
      { x: before(box.x - NODE_W - placementGap), y: ideal.y },
      { x: after(box.right + placementGap), y: ideal.y },
    )
    bottom = Math.max(bottom, box.bottom)
  }
  options.sort((a, b) => Math.hypot(a.x - ideal.x, a.y - ideal.y) - Math.hypot(b.x - ideal.x, b.y - ideal.y))
  return options.find(free) ?? { x: ideal.x, y: after(bottom + placementGap) }
}
