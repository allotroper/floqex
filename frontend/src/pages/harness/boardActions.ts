import type { Delegation, HarnessDraft, LinkTrigger, PendingWorkflow, WorkflowBinding, WorkflowSet, WorkflowSpec } from '@/api/harness'
import { findTool, grantTool, replaceTool, shareTool, standalone, toolChain, type Change } from './boardTools'
import { bindingKey, graphLayout, levels, roleKey, terminalKey } from './graphLayout'
import { brokenReference, linkTrigger, lookup, modes, newBinding, textField, updateBindings } from './workflowBindings'

type Stage = 'pre' | 'post' | 'handoff'
const sharedChain = '多个角色正在共用此工作流，请先转为独立节点或断开其他角色的连线'

function options(trigger?: LinkTrigger, description?: string) {
  return { ...(trigger && { trigger }), ...(description && { description }) }
}

function invalidOptions(trigger?: LinkTrigger, description?: string) {
  if (trigger && trigger !== 'sequence' && trigger !== 'on_demand') return '请选择执行方式'
  if (description?.includes('\0') || (description && Array.from(description).length > 4096))
    return '调用说明无效或超过 4096 个字符'
}

// A role may be unreachable while editing. Links still have to respect
// permissions, acyclicity, delegation depth and the number of children.
function connect(draft: HarnessDraft, delegations: Delegation[]): Change {
  const all = [draft.root_role, ...draft.roles]
  const targets = new Map<string, Set<string>>()
  for (const { from, to } of delegations) {
    const source = all.find(role => role.id === from)
    if (!source || !draft.roles.some(role => role.id === to)) return { error: '请选择画布上的子角色作为目标' }
    if (source.app_id) return { error: '引用角色不能连接下游角色' }
    if (from === to) return { error: '不能连接角色自身' }
    const next = targets.get(from) ?? new Set<string>()
    if (next.has(to)) return { error: '两个角色之间已有连线' }
    next.add(to)
    if (next.size > draft.limits.max_children) return { error: '已达到此角色的下游数量上限' }
    targets.set(from, next)
  }
  const depths = levels(all, delegations)
  if (!depths) return { error: '连接后会形成循环' }
  if (Math.max(...depths.values()) > draft.limits.max_depth) return { error: '连接后会超过委派深度上限' }
  return { draft: { ...draft, delegations } }
}

export function connectRoles(draft: HarnessDraft, from: string, to: string, trigger?: LinkTrigger, description?: string): Change {
  return connect(draft, [...draft.delegations, { from, to, workflows: [], ...options(trigger, description) }])
}

function invalidReview(rows: WorkflowBinding[] = []) {
  let approved = false
  let changed = false
  for (const row of rows) {
    if (row.mode === 'review') {
      approved = true
      changed = false
    } else if (approved && (row.mode === 'append' || row.mode === 'replace')) changed = true
  }
  return changed
}

function conflictingArgument(draft: HarnessDraft, from: string, specs: WorkflowSpec[]) {
  const shared = new Map<string, string>()
  for (const edge of draft.delegations) {
    if (edge.from !== from) continue
    // Automatic branches share one model output. A callable branch has its
    // own argument schema, but its internal steps still share those inputs.
    const types = linkTrigger(edge) === 'sequence' ? shared : new Map<string, string>()
    for (const binding of edge.workflows ?? []) {
      for (const field of [textField, ...lookup(specs, binding)?.inputs ?? []]) {
        if (binding.inputs?.[field.name]?.source !== 'argument') continue
        if (types.has(field.name) && types.get(field.name) !== field.type) return field.name
        types.set(field.name, field.type)
      }
    }
  }
}

// Each unfinished chain has one open input, one open output, or both.
// Joining the final ends materializes an ordinary executable workflow list.
// A failed join leaves both pieces, including their configured inputs, intact.
function putPending(draft: HarnessDraft, rows: PendingWorkflow[]): Change {
  if (rows.reduce((total, row) => total + row.workflows.length, 0) > 256)
    return { error: '待连接的工作流已达到 256 个，请先完成部分连线' }
  return { draft: { ...draft, pending_workflows: rows } }
}

function convert(row: WorkflowBinding, stage: Stage): WorkflowBinding | { error: string } {
  const equivalents: Record<string, string> = { validate: 'review', review: 'validate', reference: 'keep', keep: 'reference' }
  const allowed = Object.keys(modes[stage])
  const prior = row.mode || 'replace'
  const mode = allowed.includes(prior) ? prior : equivalents[prior]
  if (!allowed.includes(mode))
    return { error: '「' + (row.name || row.id) + '」的处理方式不适用于此处，请在节点设置中修改' }
  const next = { ...row, mode }
  if (stage !== 'handoff' && row.inputs) {
    // New cards provisionally expose custom fields as role arguments. An
    // input or result processor has no role call. Let its editor request a
    // valid mapping instead of passing the whole message to every field.
    const inputs = { ...row.inputs }
    for (const [name, input] of Object.entries(inputs)) {
      if (input.source !== 'argument') continue
      if (input.required || input.description || name === 'text')
        return { error: '「' + (row.name || row.id) + '」的参数「' + name + '」需由上游角色提供，请先修改取值来源' }
      delete inputs[name]
    }
    next.inputs = inputs
  }
  return next
}

function complete(draft: HarnessDraft, source: string, target: string, chain: PendingWorkflow, specs?: WorkflowSpec[]): Change {
  const root = draft.root_role
  const roles = [root, ...draft.roles]
  const from = roles.find(r => roleKey(r.id) === source)
  const to = roles.find(r => roleKey(r.id) === target)
  const stage = source === 'start' ? 'pre' : target === 'end' ? 'post' : 'handoff'
  if (stage === 'pre' && to !== root) return { error: '开始节点的工作流需要接到主角色' }
  const workflows: WorkflowBinding[] = []
  for (const row of chain.workflows) {
    const mapped = convert(row, stage)
    if ('error' in mapped) return mapped
    workflows.push(mapped)
  }
  let next: HarnessDraft
  if (stage === 'handoff') {
    if (!from || !to) return { error: '请连接两个角色' }
    const existing = draft.delegations.find(e => e.from === from.id && e.to === to.id)
    if (existing?.workflows?.length) return { error: '这两个角色之间已有工作流，请先断开原连线' }
    const edge = { from: from.id, to: to.id, workflows,
      ...options(chain.trigger ?? existing?.trigger, chain.description ?? existing?.description) }
    const result = connect(draft, existing ? draft.delegations.map(e => e === existing ? edge : e) : [...draft.delegations, edge])
    if ('error' in result) return result
    next = result.draft
    const conflict = specs && conflictingArgument(next, from.id, specs)
    if (conflict) return { error: '上游角色的同名参数「' + conflict + '」类型冲突，请调整取值来源' }
  } else {
    const role = stage === 'pre' ? to : from
    if (!role || role.app_id) return { error: '请连接本地角色' }
    if (role.workflows?.[stage]?.length || role === root && draft.workflows?.[stage]?.length)
      return { error: '此处已有工作流，请断开原连线再串行连接' }
    // A retained empty list on a legacy root role lets us restore that
    // role's own processors. New chains use the team's execution points.
    const restoreRoot = root.workflows?.[stage] !== undefined && draft.workflows?.[stage] === undefined
    const owner = role !== root || restoreRoot ? role : undefined
    if (stage === 'post' && invalidReview(workflows))
      return { error: '审核后正文会再次修改，请将审核节点放在最后一次修改之后' }
    next = updateBindings(draft, owner, stage, workflows)
    if (stage === 'post' && role === root && draft.end_detached) next.end_detached = false
  }
  const error = brokenReference(next)
  return error ? { error } : { draft: next }
}

function openEnd(rows: PendingWorkflow[], key: string, side: 'from' | 'to') {
  return rows.find(row => {
    const index = side === 'from' ? 0 : row.workflows.length - 1
    return !row[side] && row.workflows.length && bindingKey(row.workflows[index].id) === key
  })
}

export function connectNodes(draft: HarnessDraft, from: string, to: string, specs?: WorkflowSpec[],
  trigger?: LinkTrigger, description?: string): Change {
  const error = invalidOptions(trigger, description)
  if (error) return { error }
  if (from === to) return { error: '不能连接节点自身' }
  const roles = [draft.root_role, ...draft.roles]
  const source = roles.find(role => roleKey(role.id) === from)
  const target = roles.find(role => roleKey(role.id) === to)
  if (trigger === 'on_demand' && (!source || to === 'end'))
    return { error: '只有从角色发起的工作流或角色分支可以按需调用' }
  // Root delivery is a first-class connection. It neither delegates a new
  // task nor creates a workflow. Never short-circuit an existing review.
  if (to === 'end' && source) {
    if (source !== draft.root_role) return { error: '只有主智能体可以直连结束，子角色的结果会自动返回上游' }
    if (draft.workflows?.post?.length || source.workflows?.post?.length)
      return { error: '主智能体已通过结果处理工作流连接到结束，不能绕过这些节点' }
    return { draft: draft.end_detached ? { ...draft, end_detached: false } : draft }
  }
  if (from === 'start' && target) {
    if (target !== draft.root_role) return { error: '开始节点只能直接连接主智能体' }
    if (draft.workflows?.pre?.length || target.workflows?.pre?.length)
      return { error: '开始节点已通过工作流连接主智能体，不能绕过这些节点' }
    return { draft }
  }
  if (source?.app_id) return { error: '引用角色不能连接下游角色' }
  if (source && target) return connectRoles(draft, source.id, target.id, trigger, description)
  const shared = findTool(draft, to)
  if (shared) {
    if (!source || !trigger) return { error: '请从角色连接此工作流并选择执行方式' }
    if (trigger === 'on_demand') return shareTool(draft, source, shared)
    if (shared.members.includes(source.id)) return { error: '请点击已有连线修改执行方式' }
    if (Object.values(shared.binding.inputs ?? {}).some(input => input.source === 'step'))
      return { error: '此工作流引用了其他角色的前序结果，请先修改输入映射' }
    const spec = lookup(specs ?? [], shared.binding)
    if (!spec) return { error: '此版本不可用，请先在节点设置中更新版本' }
    // Automatic execution needs its own downstream path. Reuse the settings,
    // but leave the original card and its callable permissions untouched.
    const copy = { ...newBinding('tools', spec, shared.binding), mode: 'replace' }
    const chain = { from, trigger, workflows: [copy], description: copy.description }
    const result = putPending(draft, [...draft.pending_workflows ?? [], chain])
    return 'error' in result ? result : { ...result, createdKey: bindingKey(copy.id) }
  }

  // Extending a single tool turns it into the first step of a branch.
  // Only commit the change if every new connection is valid.
  const tool = findTool(draft, from)
  if (tool && tool.members.length !== 1) return { error: sharedChain }
  const rows = draft.pending_workflows ?? []
  const left = tool ? toolChain(tool) : openEnd(rows, from, 'to')
  const right = openEnd(rows, to, 'from')
  if (!source && from !== 'start' && !left) return { error: '请选择可用的输出端，已有连线请先断开' }
  if (!target && to !== 'end' && !right) return { error: '请选择可用的输入端，已有连线请先断开' }
  if (!left && !right) return { error: '请连接工作流节点' }
  if (left === right) return { error: '连接后会形成循环' }
  const head = left ? left.from : from
  const tail = right ? right.to : to
  // Detached cards may remember their last trigger. A fixed endpoint can
  // replace that hint, but must not silently change a connected role's call.
  const fixed = head === 'start' || !head && tail === 'end'
  const requested = trigger ?? left?.trigger ?? right?.trigger
  const selected = fixed && requested ? 'sequence' : requested
  if ((head === 'start' || tail === 'end') && selected === 'on_demand')
    return { error: '开始和结束之间的处理必须依次执行。请先将入口改为依次执行，或将按需分支连接到子角色' }
  const workflows = [...(left?.workflows ?? []), ...(right?.workflows ?? [])]
  if (workflows.length > 64) return { error: '一条连线最多串联 64 个工作流' }
  const pending = rows.filter(row => row !== left && row !== right)
  const chain = { ...(head && { from: head }), ...(tail && { to: tail }), workflows,
    ...options(selected, description ?? left?.description ?? right?.description) }
  const next = { ...(tool ? replaceTool(draft, tool) : draft), pending_workflows: pending }
  if (head && tail) return complete(next, head, tail, chain, specs)
  if (source && standalone(chain)) return grantTool(next, source, chain)
  return putPending(next, [...pending, chain])
}

// Execution mode belongs to the role's outgoing connection, never to an
// internal step of the same branch or the generated return path.
export function setLinkTrigger(draft: HarnessDraft, from: string, to: string, trigger: LinkTrigger,
  description?: string, specs?: WorkflowSpec[]): Change {
  const error = invalidOptions(trigger, description)
  if (error) return { error }
  const source = [draft.root_role, ...draft.roles].find(role => roleKey(role.id) === from)
  if (!source || source.app_id) return { error: '请在上游角色发出的连线上设置执行方式' }
  const pending = draft.pending_workflows ?? []
  const tool = findTool(draft, to)
  if (tool?.members.includes(source.id)) {
    if (trigger === 'on_demand') {
      const row = { ...tool.binding, description: description ?? tool.binding.description }
      return { draft: replaceTool(draft, tool, row) }
    }
    if (tool.members.length !== 1) return { error: sharedChain }
    const chain = toolChain(tool)
    chain.trigger = trigger
    chain.description = description ?? chain.description
    return putPending(replaceTool(draft, tool), [...pending, chain])
  }
  const piece = pending.find(row => row.from === from && bindingKey(row.workflows[0].id) === to)
  if (piece) {
    const chain = { ...piece, trigger, description: description ?? piece.description }
    if (standalone(chain)) {
      const next = { ...draft, pending_workflows: pending.filter(row => row !== piece) }
      return grantTool(next, source, chain)
    }
    return putPending(draft, pending.map(row => row === piece ? chain : row))
  }
  const edge = draft.delegations.find(e => {
    if (e.from !== source.id) return false
    const first = e.workflows?.[0] ?? draft.roles.find(role => role.id === e.to)?.workflows?.pre?.[0]
    return (first ? bindingKey(first.id) : roleKey(e.to)) === to
  })
  if (!edge) return { error: '只有角色分支可以切换执行方式，不能绕过结果处理工作流' }
  const updated = { ...edge, workflows: edge.workflows ?? [], trigger, description: description ?? edge.description }
  const next = { ...draft, delegations: draft.delegations.map(row => row === edge ? updated : row) }
  const conflict = specs && conflictingArgument(next, source.id, specs)
  if (conflict) return { error: '上游角色的同名参数「' + conflict + '」类型冲突，请调整取值来源' }
  return { draft: next }
}

// The ends of each fragment remain connected to the same anchors. In
// particular, cutting a workflow never deletes it or creates a shortcut.
function split(row: PendingWorkflow, index: number, remove = false) {
  const before = row.workflows.slice(0, index)
  const after = row.workflows.slice(index + (remove ? 1 : 0))
  const parts: PendingWorkflow[] = []
  const settings = options(row.trigger, row.description)
  if (before.length) parts.push({ ...(row.from && { from: row.from }), ...settings, workflows: before })
  if (after.length) parts.push({ ...(row.to && { to: row.to }), ...(!before.length && settings), workflows: after })
  return parts
}

function gap(row: PendingWorkflow, from: string, to: string) {
  const keys = [row.from, ...row.workflows.map(w => bindingKey(w.id)), row.to]
  return keys.findIndex((key, i) => key === from && keys[i + 1] === to)
}

export function disconnectNodes(draft: HarnessDraft, from: string, to: string): Change {
  const pending = draft.pending_workflows ?? []
  const tool = findTool(draft, to)
  if (tool) {
    const role_ids = tool.members.filter(id => roleKey(id) !== from)
    if (role_ids.length === tool.members.length) return { error: '此角色未连接该工作流' }
    if (role_ids.length) return { draft: replaceTool(draft, tool, { ...tool.binding, role_ids }) }
    const chain = toolChain(tool)
    delete chain.from
    return putPending(replaceTool(draft, tool), [...pending, chain])
  }
  for (const row of pending) {
    const index = gap(row, from, to)
    if (index >= 0) return putPending(draft, pending.flatMap(r => r === row ? split(r, index) : [r]))
  }
  const graph = graphLayout(draft)
  const link = graph.links.find(l => l.from === from && l.to === to)
  if (!link || link.returning || link.kind === 'tool' || link.kind === 'manual') return { error: '此连线无法断开' }
  if (from === roleKey(draft.root_role.id) && to === 'end') return { draft: { ...draft, end_detached: true } }
  if (link.kind === 'delegate') {
    for (const edge of draft.delegations) {
      const child = draft.roles.find(r => r.id === edge.to)
      const first = child?.workflows?.pre?.[0]
      const line = { ...edge, from: roleKey(edge.from), to: roleKey(edge.to), workflows: edge.workflows ?? [] }
      const index = gap(first ? { ...line, to: bindingKey(first.id) } : line, from, to)
      if (index < 0) continue
      const next = { ...draft, delegations: draft.delegations.filter(e => e !== edge) }
      return putPending(next, [...pending, ...split(line, index)])
    }
    return { error: '原角色连线已不存在' }
  }
  const source = graph.nodes.find(n => n.key === from)
  const target = graph.nodes.find(n => n.key === to)
  const node = source?.binding ? source : target
  const stage = node?.target.stage
  if (!node?.binding || stage !== 'pre' && stage !== 'post') return { error: '开始和结束之间的默认路径不能断开' }
  const owner = [draft.root_role, ...draft.roles].find(role => role.id === node.target.roleId)
  const role = owner ?? draft.root_role
  // Splitting shared inputs, a multi-branch join, or an older mixed
  // root/team list would change unrelated roles. Keep their ownership.
  if (stage === 'pre' && role !== draft.root_role ||
      role === draft.root_role && draft.workflows?.[stage]?.length && role.workflows?.[stage]?.length ||
      source?.binding && target?.binding && source.target.roleId !== target.target.roleId ||
      target?.binding && graph.links.filter(l => l.to === to && l.kind === 'sequence' && !l.returning).length > 1) {
    return { error: '此处涉及多段角色处理，请在工作流节点设置中修改' }
  }
  const workflows = (owner ?? draft).workflows?.[stage] ?? []
  const index = source?.binding ? workflows.findIndex(w => w.id === source.binding!.id) + 1 : 0
  const line = stage === 'pre' ? { from: 'start', to: roleKey(role.id), workflows }
    : { from: roleKey(role.id), to: 'end', workflows }
  const next = updateBindings(draft, owner, stage, [])
  if (stage === 'post' && role === draft.root_role) next.end_detached = true
  const error = brokenReference(next)
  return error ? { error } : putPending(next, [...pending, ...split(line, index)])
}

export function removePending(draft: HarnessDraft, id: string): HarnessDraft {
  const pending = draft.pending_workflows ?? []
  const row = pending.find(r => r.workflows.some(w => w.id === id))
  if (!row) return draft
  const index = row.workflows.findIndex(w => w.id === id)
  return cleanLayout({ ...draft, pending_workflows: pending.flatMap(r => r === row ? split(r, index, true) : [r]) })
}

export function detachRole(draft: HarnessDraft, id: string): HarnessDraft {
  const key = roleKey(id)
  if (!draft.pending_workflows?.some(row => row.from === key || row.to === key)) return draft
  return { ...draft, pending_workflows: draft.pending_workflows.map(row =>
    row.from === key || row.to === key ? { ...options(row.trigger, row.description), workflows: row.workflows } : row) }
}

export function cleanLayout(draft: HarnessDraft): HarnessDraft {
  const roles = [draft.root_role, ...draft.roles]
  const keys = new Set(roles.map(role => role.id))
  keys.add(terminalKey('start'))
  keys.add(terminalKey('end'))
  const add = (rows?: WorkflowBinding[]) => rows?.forEach(row => keys.add(bindingKey(row.id)))
  const addSet = (set?: WorkflowSet) => {
    add(set?.pre)
    add(set?.post)
    add(set?.tools)
  }
  addSet(draft.workflows)
  for (const role of roles) addSet(role.workflows)
  for (const edge of draft.delegations) add(edge.workflows)
  for (const row of draft.pending_workflows ?? []) add(row.workflows)
  // Chat access follows the card ID across reconnects and trigger changes,
  // not the underlying app. Only standalone manual cards own a position.
  const manual = draft.workflows?.manual
  const kept = manual?.filter(row => !row.source_binding_id || keys.has(bindingKey(row.source_binding_id)))
  add(kept?.filter(row => !row.source_binding_id))
  const next = kept?.length === manual?.length ? draft : { ...draft, workflows: { ...draft.workflows, manual: kept } }
  const stale = Object.keys(draft.layout ?? {}).filter(key => !keys.has(key))
  if (!stale.length) return next
  const layout = { ...draft.layout }
  for (const key of stale) delete layout[key]
  return { ...next, layout }
}
