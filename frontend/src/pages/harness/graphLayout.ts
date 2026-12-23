import type { Delegation, HarnessDraft, LinkTrigger, NodeStage, Role, WorkflowBinding } from '@/api/harness'
import type { RunTarget } from './graphRun'
import { linkTrigger } from './workflowBindings'

export type Point = { x: number; y: number }
export type Box = Point & { w: number; h: number }
export type GraphNode = Box & {
  key: string
  layoutId?: string
  target: RunTarget
  binding?: WorkflowBinding
  sequence?: number
  pending?: boolean
  role?: Role
}
export interface Link {
  kind: 'sequence' | 'delegate' | 'tool' | 'manual'
  path: string
  directPath?: string
  from: string
  to: string
  removable: boolean
  conditional?: boolean
  returning?: boolean
  trigger?: LinkTrigger
  description?: string
}

type Route = Pick<Link, 'kind' | 'conditional' | 'returning' | 'trigger' | 'description'> & {
  source: GraphNode
  target: GraphNode
  direct?: GraphNode
}

const pad = 36
const card = 210
const gap = 84
const pitch = 188
const workflowHeight = 112
const roleHeight = 78
export const roleKey = (id: string) => 'role:' + id
export const bindingKey = (id: string) => 'binding:' + id
export const terminalKey = (id: 'start' | 'end') => 'terminal:' + id

export function levels(roles: Role[], edges: Delegation[]) {
  const result = new Map<string, number>()
  while (result.size < roles.length) {
    const before = result.size
    for (const { id } of roles) {
      if (result.has(id)) continue
      const parents = edges.filter(e => e.to === id)
      if (parents.every(e => result.has(e.from))) {
        result.set(id, Math.max(0, ...parents.map(e => result.get(e.from)! + 1)))
      }
    }
    if (before === result.size) return null
  }
  return result
}

// The runnable configuration supplies completed paths. Incomplete chains are
// separate draft objects, with at most one endpoint attached to the graph.
export function disconnectedNodes(draft: HarnessDraft) {
  const reached = new Set([draft.root_role.id])
  for (const id of reached) for (const edge of draft.delegations) {
    if (edge.from === id) reached.add(edge.to)
  }
  return [
    ...(draft.end_detached ? [{ key: 'end', name: '结束' }] : []),
    ...draft.roles.filter(r => !reached.has(r.id)).map(r => ({ key: roleKey(r.id), name: r.name || r.id })),
    ...(draft.pending_workflows ?? []).flatMap(chain => chain.workflows.map(row => ({
      key: bindingKey(row.id), name: row.name || row.id,
    }))),
  ]
}

export function graphNodes(draft: HarnessDraft) {
  return topology(draft).nodes
}

function topology(draft: HarnessDraft) {
  const nodes: GraphNode[] = []
  const routes: Route[] = []
  const add = (n: Omit<GraphNode, 'x' | 'y'>) => {
    const node: GraphNode = { ...n, x: 0, y: 0 }
    nodes.push(node)
    return node
  }
  const terminal = (key: 'start' | 'end') => add({ key, layoutId: terminalKey(key), target: { kind: key }, w: 128, h: 58 })
  const start = terminal('start')
  const end = terminal('end')
  const mainPath = new Set([start, end])
  const manual = new Map<string, string>()
  for (const row of draft.workflows?.manual ?? []) {
    if (row.source_binding_id) manual.set(row.source_binding_id, row.id)
  }
  function flow(binding: WorkflowBinding, stage?: NodeStage, roleId?: string, from?: string, sequence?: number) {
    const key = bindingKey(binding.id)
    return add({ key, layoutId: key, w: card, h: workflowHeight, binding, sequence, pending: !stage,
      target: { kind: 'workflow', roleId, from, stage, bindingId: binding.id, roleIds: binding.role_ids,
        manualBindingId: manual.get(binding.id) } })
  }
  function steps(stage: 'pre' | 'post', owner?: Role) {
    return ((owner ?? draft).workflows?.[stage] ?? []).map(b => flow(b, stage, owner?.id))
  }
  const all = [draft.root_role, ...draft.roles]
  const roles = new Map(all.map(role => {
    const root = role.id === draft.root_role.id
    const before = root ? [...steps('pre'), ...steps('pre', role)] : steps('pre', role)
    const model = add({ key: roleKey(role.id), layoutId: role.id, role, w: card, h: roleHeight,
      target: { kind: 'role', roleId: role.id, reference: !!role.app_id } })
    const result = root ? [...steps('post', role), ...steps('post')] : steps('post', role)
    const path = root ? [start, ...before, model] : [...before, model]
    if (root) for (const node of [...path, ...result]) mainPath.add(node)
    for (let i = 1; i < path.length; i++) {
      routes.push({ source: path[i - 1], target: path[i], kind: 'sequence' })
    }
    return [role.id, { model, first: before[0] ?? model, result }]
  }))

  for (const edge of draft.delegations) {
    const { from, to, workflows = [] } = edge
    const parent = roles.get(from)
    const child = roles.get(to)
    if (!parent || !child) continue
    let source = parent.model
    for (let i = 0; i <= workflows.length; i++) {
      const target = i < workflows.length ? flow(workflows[i], 'handoff', to, from, i + 1) : child.first
      const trigger = i === 0 ? linkTrigger(edge) : undefined
      routes.push({ source, target, kind: 'delegate', trigger, conditional: trigger === 'on_demand',
        description: trigger && edge.description })
      source = target
    }
  }

  // Each child returns its result to the task that created it. These return
  // paths do not schedule a second call or create a cycle in the task graph.
  const root = roles.get(draft.root_role.id)!
  for (const role of roles.values()) {
    let source = role.model
    for (const target of role.result) {
      routes.push({ source, target, kind: 'sequence' })
      source = target
    }
    if (role === root && !draft.end_detached) routes.push({ source, target: end, kind: 'sequence' })
  }
  for (const edge of draft.delegations) {
    const { from, to } = edge
    const parent = roles.get(from)
    const child = roles.get(to)
    if (!parent || !child) continue
    routes.push({ source: child.result[child.result.length - 1] ?? child.model, target: parent.model, kind: 'sequence',
      returning: true, conditional: linkTrigger(edge) === 'on_demand' })
  }
  const anchors = new Map(nodes.map(node => [node.key, node]))
  for (const chain of draft.pending_workflows ?? []) {
    const path = chain.workflows.map(binding => flow(binding))
    const source = chain.from && anchors.get(chain.from)
    const target = chain.to && anchors.get(chain.to)
    if (source) path.unshift(source)
    if (target) path.push(target)
    for (let i = 1; i < path.length; i++) {
      const trigger = path[i - 1].role ? linkTrigger(chain) : undefined
      routes.push({ source: path[i - 1], target: path[i], kind: 'sequence', trigger,
        conditional: trigger === 'on_demand', description: trigger && chain.description })
    }
  }
  for (const row of draft.workflows?.manual ?? []) {
    if (row.source_binding_id) continue
    routes.push({ source: root.model, target: flow(row, 'manual'), kind: 'manual', direct: root.result[0] ?? end })
  }
  function tools(rows: WorkflowBinding[] = [], owner?: string) {
    for (const row of rows) {
      const target = flow(row, 'tools', owner)
      for (const id of owner ? [owner] : row.role_ids ?? []) {
        const source = roles.get(id)?.model
        if (source) routes.push({ source, target, kind: 'tool', trigger: 'on_demand', conditional: true, description: row.description })
      }
    }
  }
  tools(draft.workflows?.tools)
  for (const role of all) tools(role.workflows?.tools, role.id)
  return { nodes, routes, mainPath }
}

function overlaps(a: Box, b: Box, margin: number) {
  return a.x < b.x + b.w + margin && b.x < a.x + a.w + margin &&
    a.y < b.y + b.h + margin && b.y < a.y + a.h + margin
}

// Longest-path ranks keep a shared role to the right of all its inputs.
// Explicit positions are independent of the ranks and of the role hierarchy.
function arrange({ nodes, routes, mainPath }: ReturnType<typeof topology>, layout: HarnessDraft['layout']) {
  const parents = new Map(nodes.map(n => [n, [] as GraphNode[]]))
  const children = new Map(nodes.map(n => [n, [] as GraphNode[]]))
  for (const { source, target, returning } of routes) {
    if (returning) continue
    parents.get(target)!.push(source)
    children.get(source)!.push(target)
  }
  const degree = new Map(nodes.map(n => [n, parents.get(n)!.length]))
  const queue = nodes.filter(n => !degree.get(n))
  const rank = new Map<GraphNode, number>()
  for (const node of queue) {
    rank.set(node, node.key === 'start' ? 0 : Math.max(1, ...parents.get(node)!.map(p => rank.get(p)! + 1)))
    for (const child of children.get(node)!) {
      degree.set(child, degree.get(child)! - 1)
      if (!degree.get(child)) queue.push(child)
    }
  }
  const columns: GraphNode[][] = []
  const loose: GraphNode[] = []
  for (const node of nodes) {
    if (node.key === 'end') continue
    if (!parents.get(node)!.length && !children.get(node)!.length) loose.push(node)
    else (columns[rank.get(node) ?? 1] ??= []).push(node)
  }
  // End stays to the right of the branches, even while its link is detached.
  columns.push([nodes.find(n => n.key === 'end')!])
  const ordered = new Map<GraphNode, number>()
  function visit(n: GraphNode) {
    if (ordered.has(n)) return
    ordered.set(n, ordered.size)
    for (const child of children.get(n)!) visit(child)
  }
  for (const node of queue) visit(node)
  const placed: GraphNode[] = []
  function place(n: GraphNode, point: Point) {
    n.x = point.x
    n.y = point.y
    for (const prior of placed) {
      if (overlaps(n, prior, 28)) n.y = prior.y + prior.h + 40
    }
    placed.push(n)
    placed.sort((a, b) => a.y - b.y)
  }
  for (const n of nodes) {
    if (n.layoutId && layout?.[n.layoutId]) place(n, layout[n.layoutId])
  }
  // Reserve a straight lane for delivery. Follow the upstream lane across
  // columns so a short branch ending doesn't displace the longer one.
  const branches = Math.max(...columns.map(list => list.filter(n => !mainPath.has(n)).length))
  const centerRow = Math.floor(branches / 2)
  const rows = new Map<GraphNode, number>()
  let x = pad
  for (const list of columns) {
    const w = Math.max(...list.map(n => n.w))
    list.sort((a, b) => (ordered.get(a) ?? 0) - (ordered.get(b) ?? 0))
    const used = new Set([centerRow])
    list.forEach(n => {
      let row = centerRow
      if (!mainPath.has(n)) {
        row = rows.get(parents.get(n)![0]) ?? 0
        if (used.has(row)) row = 0
        while (used.has(row)) row++
        used.add(row)
      }
      rows.set(n, row)
      if (n.layoutId && layout?.[n.layoutId]) return
      place(n, { x: x + (w - n.w) / 2, y: pad + row * pitch + (workflowHeight - n.h) / 2 })
    })
    x += w + gap
  }
  // Keep new cards in a compact row below the graph. Adding an unattached
  // node should not bend the main path or move its endpoints apart.
  const cards = loose.filter(n => !n.layoutId || !layout?.[n.layoutId])
    .sort((a, b) => Number(!!a.role) - Number(!!b.role))
  const center = pad + (x - gap - pad) / 2
  cards.forEach((n, i) => {
    const row = Math.floor(i / 3)
    const count = Math.min(3, cards.length - row * 3)
    place(n, {
      x: center - n.w / 2 + (i % 3 - (count - 1) / 2) * (card + 56),
      y: pad + (branches + 1 + row) * pitch + (workflowHeight - n.h) / 2,
    })
  })
}

function wire(source: GraphNode, target: GraphNode, nodes: GraphNode[], bends: Point[], returning = false) {
  const a = { x: source.x + source.w, y: source.y + source.h / 2 }
  const b = { x: target.x, y: target.y + target.h / 2 }
  const x = (a.x + b.x) / 2
  const middle = (a.y + b.y) / 2
  const clear = (y: number) => bends.every(point => Math.abs(x - point.x) >= 34 || Math.abs(y - point.y) >= 34)
  const obstacles = nodes.filter(n => n.x < b.x && n.x + n.w > a.x)
  if (b.x - a.x >= 60 && clear(middle) &&
    !obstacles.some(n => n.y < Math.max(a.y, b.y) + 18 && n.y + n.h > Math.min(a.y, b.y) - 18)) {
    return { x, y: middle, path: `M${a.x} ${a.y} C${x} ${a.y} ${x} ${b.y} ${b.x} ${b.y}` }
  }
  // Keep return paths clear of cards and previously routed connectors.
  const start = a.x + 32
  const finish = b.x - 32
  const left = Math.min(x - 18, start, finish)
  const right = Math.max(x + 18, start, finish)
  const blocks = nodes.filter(n => n.x < right + 12 && n.x + n.w > left - 12)
  // Loop around the outside of each branch, away from the outgoing wire.
  const above = returning && a.y < b.y
  const offset = above ? -36 : 36
  const beyond = (n: Box) => (above ? n.y : n.y + n.h) + offset
  let y = returning ? beyond(source) : middle
  for (const block of blocks.sort((a, b) => above ? b.y - a.y : a.y - b.y)) {
    while (!clear(y)) y += offset
    if (y > block.y - 26 && y < block.y + block.h + 26) y = beyond(block)
  }
  while (!clear(y)) y += offset
  const path = `M${a.x} ${a.y} H${start} V${y} H${finish} V${b.y} H${b.x}`
  return { x, y, path }
}

export function graphLayout(draft: HarnessDraft, drag?: { id: string; point: Point }) {
  const graph = topology(draft)
  const { nodes, routes } = graph
  arrange(graph, draft.layout)
  const moved = drag && nodes.find(n => n.layoutId === drag.id)
  if (drag && moved) Object.assign(moved, drag.point)
  const links: Link[] = []
  const bends: Point[] = []
  for (const { source, target, kind, returning, conditional, direct, trigger, description } of routes) {
    const { path, x, y } = wire(source, target, nodes, bends, returning)
    bends.push({ x, y })
    const removable = kind === 'tool' || kind === 'delegate' || (kind === 'sequence' && !returning &&
      !!(source.binding || target.binding || target.key === 'end'))
    links.push({ from: source.key, to: target.key, kind, path, removable, returning, conditional, trigger, description,
      directPath: direct && wire(target, direct, nodes, bends).path })
  }
  const width = Math.max(...nodes.map(n => n.x + n.w), ...bends.map(s => s.x)) + pad
  const height = Math.max(...nodes.map(n => n.y + n.h), ...bends.map(s => s.y)) + pad * 2
  return { nodes, links, width, height }
}
