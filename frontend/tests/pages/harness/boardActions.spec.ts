import assert from 'node:assert/strict'
import test from 'node:test'
import type { HarnessDraft, Role, WorkflowBinding, WorkflowSpec } from '@/api/harness'
import { cleanLayout, connectNodes, connectRoles, detachRole, disconnectNodes, removePending, setLinkTrigger } from '@/pages/harness/boardActions'
import { disconnectedNodes, graphLayout } from '@/pages/harness/graphLayout'
import { nodeRemoval } from '@/pages/harness/nodeRemoval'
import { brokenReference } from '@/pages/harness/workflowBindings'

function role(id: string): Role {
  return { id, name: id, required: true, prompt: '', provider_id: '', model_id: '' }
}
function binding(id: string, mode = 'replace'): WorkflowBinding {
  return { id, name: id, app_id: id, version_id: '901', mode }
}
function draft(...rows: WorkflowBinding[]): HarnessDraft {
  return {
    revision: 3, root_role: role('root'), roles: [role('a'), role('b')], delegations: [],
    limits: { max_depth: 3, max_steps: 32, max_children: 4 }, failure_policy: 'required', layout: {},
    pending_workflows: rows.map(row => ({ workflows: [row] })),
  }
}
function ok(result: ReturnType<typeof connectNodes>) {
  if ('error' in result) assert.fail(result.error)
  return result.draft
}
function connect(data: HarnessDraft, from: string, to: string) {
  return ok(connectNodes(data, from, to))
}
function disconnect(data: HarnessDraft, from: string, to: string) {
  return ok(disconnectNodes(data, from, to))
}
const root = 'role:root'
const child = 'role:a'
const first = 'binding:check'
const last = 'binding:result'
const pos = { x: 520, y: 48 }
const check = { ...binding('check', 'validate'), passed_field: 'passed', reason_field: 'reason' }
const dependent: WorkflowBinding = { ...binding('result'), inputs: { order: { source: 'step', step_id: check.id, field: 'order' } } }

const lookup: WorkflowBinding = { ...binding('check'), optional: true, description: '检索资料', inputs: {
  text: { source: 'argument', required: true, description: '检索关键词' }, count: { source: 'constant', value: 0 },
} }

test('角色直连可选依次执行或按需调用，修改入口连线保留说明、原角色和其他分支', () => {
  const input = draft()
  const added = ok(connectNodes(input, root, child, [], 'sequence'))
  assert.deepEqual(added.delegations, [{ from: 'root', to: 'a', workflows: [], trigger: 'sequence' }])
  const other = ok(connectNodes(added, root, 'role:b', [], 'on_demand', '需要时查证'))
  const edited = ok(setLinkTrigger(other, root, child, 'on_demand', '需要时审校'))
  assert.equal(edited.delegations[0].trigger, 'on_demand')
  assert.equal(edited.delegations[0].description, '需要时审校')
  assert.deepEqual(edited.delegations[1], other.delegations[1])
  assert.equal(edited.roles, input.roles)
  assert.equal(added.delegations[0].trigger, 'sequence')
  assert.ok('error' in setLinkTrigger(edited, child, root, 'sequence'))
  assert.ok('error' in setLinkTrigger(edited, root, 'end', 'on_demand'))
  assert.ok('error' in connectNodes(input, 'start', root, [], 'on_demand'))
  assert.ok('error' in connectNodes(input, root, child, [], 'on_demand', '文'.repeat(4097)))
})

test('单个按需工作流直接返回调用者，切换依次执行或断开时保留卡片、坐标、参数和版本', () => {
  const input = draft(lookup)
  input.layout[first] = pos
  const linked = ok(connectNodes(input, child, first, [], 'on_demand', '只查缺失的资料'))
  const tool = linked.roles[0].workflows?.tools?.[0]
  assert.deepEqual(tool, { ...lookup, description: '只查缺失的资料', mode: 'tool' })
  assert.deepEqual(linked.pending_workflows, [])
  assert.equal(linked.root_role.workflows, undefined)
  assert.equal(linked.workflows?.tools, undefined)
  const updated = ok(setLinkTrigger(linked, child, first, 'on_demand', '只查本地库'))
  const staged = ok(setLinkTrigger(updated, child, first, 'sequence'))
  assert.deepEqual(staged.roles[0].workflows?.tools, [])
  assert.equal(staged.pending_workflows?.[0].trigger, 'sequence')
  assert.deepEqual(staged.pending_workflows?.[0].workflows[0], { ...lookup, description: '只查本地库' })
  assert.deepEqual(ok(setLinkTrigger(staged, child, first, 'on_demand')).roles, updated.roles)
  const detached = disconnect(updated, child, first)
  assert.deepEqual(detached.roles[0].workflows?.tools, [])
  assert.equal(detached.pending_workflows?.[0].from, undefined)
  assert.equal(detached.pending_workflows?.[0].workflows[0].id, lookup.id)
  assert.deepEqual(cleanLayout(detached).layout[first], pos)
  assert.deepEqual(connect(detached, child, first).roles, updated.roles)
  assert.deepEqual(input.pending_workflows, [{ workflows: [lookup] }])
})

test('按需分支任意顺序接通，只有独立工具可继续串联，下游校验与调用参数不丢失', () => {
  const extra = { ...dependent, mode: 'validate', passed_field: 'approved' }
  const links = [[root, first], [first, last], [last, child]]
  for (const order of [[0, 1, 2], [0, 2, 1], [1, 0, 2], [1, 2, 0], [2, 0, 1], [2, 1, 0]]) {
    let d = draft(lookup, extra)
    for (const i of order) {
      const [from, to] = links[i]
      d = i ? connect(d, from, to) : ok(connectNodes(d, from, to, [], 'on_demand', '检索资料'))
    }
    assert.deepEqual(d.delegations, [{ from: 'root', to: 'a', trigger: 'on_demand', description: '检索资料', workflows: [lookup, extra] }])
    assert.equal(d.root_role.workflows?.tools?.length ?? 0, 0)
    assert.deepEqual(d.pending_workflows, [])
    for (const [from, to] of links) {
      const cut = disconnect(d, from, to)
      assert.equal(cut.pending_workflows?.[0].trigger, 'on_demand')
      assert.equal(cut.pending_workflows?.[0].description, '检索资料')
      assert.equal(cut.root_role.workflows?.tools?.length ?? 0, 0)
      assert.deepEqual(connect(cut, from, to).delegations, d.delegations)
    }
    const automatic = ok(setLinkTrigger(d, root, first, 'sequence'))
    assert.equal(automatic.delegations[0].trigger, 'sequence')
    assert.deepEqual(automatic.delegations[0].workflows, [lookup, extra])
    assert.deepEqual(ok(setLinkTrigger(automatic, root, first, 'on_demand')).delegations, d.delegations)
    assert.ok('error' in setLinkTrigger(automatic, first, last, 'on_demand'))
  }
})

test('多角色连接同一工作流时共享工具，断开只撤销指定角色，最后一个角色离开保留卡片', () => {
  const input = draft(lookup)
  const one = ok(connectNodes(input, child, first, [], 'on_demand'))
  const two = ok(connectNodes(one, root, first, [], 'on_demand'))
  assert.deepEqual(two.roles[0].workflows?.tools, [])
  assert.deepEqual(two.workflows?.tools, [{ ...lookup, mode: 'tool', role_ids: ['a', 'root'] }])
  assert.ok('error' in connectNodes(two, root, first, [], 'on_demand'))
  assert.ok('error' in connectNodes(two, 'role:b', first, [], 'sequence'))
  const spec: WorkflowSpec = { app_id: 'check', version_id: '901', current: true, name: '检索' }
  const auto = ok(connectNodes(two, 'role:b', first, [spec], 'sequence'))
  const copy = auto.pending_workflows?.[0]
  assert.ok(copy)
  assert.equal(copy.from, 'role:b')
  assert.equal(copy.trigger, 'sequence')
  assert.notEqual(copy.workflows[0].id, lookup.id)
  assert.deepEqual(copy.workflows[0].inputs, lookup.inputs)
  assert.equal(copy.workflows[0].mode, 'replace')
  assert.equal(copy.workflows[0].role_ids, undefined)
  assert.deepEqual(auto.workflows, two.workflows)
  assert.deepEqual(disconnectedNodes(auto).filter(n => n.key.startsWith('binding:')).map(n => n.key), ['binding:' + copy.workflows[0].id])
  assert.ok('error' in connectNodes(two, first, 'role:b'))
  assert.ok('error' in setLinkTrigger(two, child, first, 'sequence'))
  assert.ok('error' in disconnectNodes(two, 'role:b', first))
  const three = ok(connectNodes(two, 'role:b', first, [], 'on_demand'))
  const revoked = disconnect(three, child, first)
  assert.deepEqual(revoked.workflows?.tools?.[0].role_ids, ['root', 'b'])
  const lastRole = disconnect(revoked, 'role:b', first)
  const free = disconnect(lastRole, root, first)
  assert.deepEqual(free.workflows?.tools, [])
  assert.deepEqual(free.pending_workflows?.[0].workflows, [lookup])
  assert.deepEqual(three.workflows?.tools?.[0].role_ids, ['a', 'root', 'b'])
})

test('不共享私有前序结果，不给引用角色或已独立绑定的角色额外授权', () => {
  const d = draft()
  d.root_role.workflows = { pre: [check], tools: [{ ...dependent, mode: 'tool' }] }
  assert.ok('error' in connectNodes(d, child, last, [], 'on_demand'))
  const input = draft(lookup)
  input.roles[1].app_id = 'published'
  input.roles[0].workflows = { tools: [{ ...lookup, mode: 'tool', id: 'other' }] }
  const one = ok(connectNodes(input, root, first, [], 'on_demand'))
  assert.ok('error' in connectNodes(one, child, first, [], 'on_demand'))
  assert.ok('error' in connectNodes(one, 'role:b', first, [], 'on_demand'))
  assert.equal(one.root_role.workflows?.tools?.[0].id, lookup.id)
})

test('按需连接不会绕过结束节点或把校验节点静默转成独立工具', () => {
  const pending = ok(connectNodes(draft(check), root, first, [], 'on_demand'))
  assert.deepEqual(pending.pending_workflows?.[0].workflows, [check])
  assert.equal(pending.root_role.workflows, undefined)
  const chain = connect(pending, first, child)
  assert.equal(chain.delegations[0].trigger, 'on_demand')
  assert.equal(chain.delegations[0].workflows?.[0].passed_field, 'passed')
  const dest = connect(draft(check), first, 'end')
  assert.ok('error' in connectNodes(dest, root, first, [], 'on_demand'))
  assert.ok('error' in connectNodes(pending, first, 'end'))
  const reviewed = connect(dest, root, first)
  assert.ok('error' in setLinkTrigger(reviewed, root, first, 'on_demand'))
  const standalone = ok(connectNodes(draft(lookup), root, first, [], 'on_demand'))
  assert.ok('error' in connectNodes(standalone, first, 'end'))
  assert.equal(standalone.root_role.workflows?.tools?.length, 1)
  const released = disconnect(standalone, root, first)
  assert.equal(released.pending_workflows?.[0].trigger, 'on_demand')
  // Saving an explicit trigger and then dropping the field looks like a stale client.
  for (const draft of [connect(released, 'start', first), connect(released, first, 'end')]) {
    assert.equal(draft.pending_workflows?.[0].trigger, 'sequence')
  }
})

test('自动执行与按需委派并存时，主智能体可直连结束，断开重接不改变任何子任务', () => {
  const data = draft()
  data.delegations = [{ from: 'root', to: 'a', workflows: [check] }, { from: 'root', to: 'b' }]
  assert.equal(connect(data, root, 'end'), data)
  assert.deepEqual(graphLayout(data).links.filter(l => l.to === 'end').map(l => l.from), [root])
  const cut = disconnect(data, root, 'end')
  assert.equal(cut.end_detached, true)
  assert.deepEqual(disconnectedNodes(cut), [{ key: 'end', name: '结束' }])
  assert.ok(!graphLayout(cut).links.some(l => l.to === 'end'))
  assert.ok('error' in connectNodes(cut, child, 'end'))
  const restored = connect(cut, root, 'end')
  assert.deepEqual(restored, { ...data, end_detached: false })
  assert.deepEqual(disconnectedNodes(restored), [])
  assert.equal(connect(restored, root, 'end'), restored)
})

test('结束节点可以重新经由结果处理工作流接回主角色，直接拖线不能绕过审核', () => {
  const detached = disconnect(draft(check), root, 'end')
  const ready = connect(connect(detached, first, 'end'), root, first)
  assert.equal(ready.end_detached, false)
  assert.equal(ready.workflows?.post?.[0].mode, 'review')
  assert.deepEqual(graphLayout(ready).links.filter(l => l.to === 'end').map(l => l.from), [first])
  assert.ok('error' in connectNodes(ready, root, 'end'))
  assert.ok('error' in disconnectNodes(ready, root, 'end'))
  assert.equal(connect(ready, 'start', root), ready)
})

test('任意顺序手动连接两个工作流，两端接通才自动委派，结构化输入、顺序与布局均保留', () => {
  const order: WorkflowBinding = { ...check, inputs: { test: { source: 'argument', description: '订单号', required: true } } }
  const input = draft(order, dependent)
  input.layout = { [first]: pos, [last]: { x: 300, y: 600 } }
  const before = structuredClone(input)
  const links = [[root, first], [first, last], [last, child]]
  for (const sequence of [[0, 1, 2], [0, 2, 1], [1, 0, 2], [1, 2, 0], [2, 0, 1], [2, 1, 0]]) {
    let data = input
    for (const i of sequence) {
      assert.deepEqual(data.delegations, [])
      assert.equal(data.pending_workflows!.flatMap(row => row.workflows).length, 2)
      data = connect(data, links[i][0], links[i][1])
    }
    assert.deepEqual(data.pending_workflows, [])
    assert.deepEqual(data.delegations, [{ from: 'root', to: 'a', workflows: [order, dependent] }])
    assert.deepEqual(data.layout, input.layout)
    const graph = graphLayout(data)
    for (const [from, to] of links) assert.ok(graph.links.some(l => l.from === from && l.to === to && !l.conditional))
  }
  assert.deepEqual(input, before)
})

test('角色直连按需委派，补齐工作流链后原位升级，断开只移除指定连线', () => {
  const base = connect(connect(draft(check), root, child), root, 'role:b')
  assert.ok(graphLayout(base).links.some(l => l.from === root && l.to === child && l.conditional))
  assert.ok('error' in connectNodes(base, root, child))
  const data = connect(connect(base, first, child), root, first)
  assert.deepEqual(data.delegations, [
    { from: 'root', to: 'a', workflows: [check] }, { from: 'root', to: 'b', workflows: [] },
  ])
  const result = disconnect(data, root, 'role:b')
  assert.deepEqual(result.delegations, [data.delegations[0]])
  assert.deepEqual(result.pending_workflows, [])
  const rejected = { ...result, pending_workflows: [{ from: root, workflows: [binding('other')] }] }
  assert.ok('error' in connectNodes(rejected, 'binding:other', child))
  assert.deepEqual(rejected.delegations, result.delegations)
})

test('逐段断开完整链和待连接片段不删节点、不擅自直连，再次连接保留引用', () => {
  const input = draft()
  input.delegations = [{ from: 'root', to: 'a', workflows: [check, dependent] }]
  const before = structuredClone(input)
  for (const [from, to] of [[root, first], [first, last], [last, child]]) {
    const cut = disconnect(input, from, to)
    assert.deepEqual(cut.delegations, [])
    assert.deepEqual(cut.pending_workflows!.flatMap(r => r.workflows), [check, dependent])
    assert.deepEqual(connect(cut, from, to), input)
    assert.ok('error' in disconnectNodes(cut, from, to))
  }
  let split = disconnect(input, first, last)
  assert.deepEqual(split.pending_workflows, [{ from: root, workflows: [check] }, { to: child, workflows: [dependent] }])
  assert.ok('error' in connectNodes(split, root, last), '引用的前序节点已分离')
  split = disconnect(disconnect(split, root, first), last, child)
  assert.deepEqual(split, draft(check, dependent))
  assert.deepEqual(disconnect(connect(split, first, last), first, last), split)
  assert.deepEqual(input, before)
})

test('不允许接到已占用端口、自环、逆向端点、不存在节点或跨角色循环', () => {
  const input = draft(check, dependent)
  for (const [from, to] of [[root, root], [first, first], ['end', first], [first, 'start'], ['start', 'end'],
    ['role:missing', first], [last, 'role:missing'], ['binding:gone', first], [last, 'binding:gone']]) {
    assert.ok('error' in connectNodes(input, from, to))
  }
  const joined = connect(input, first, last)
  for (const [from, to] of [[first, last], [last, first], [root, last], [first, child]]) {
    assert.ok('error' in connectNodes(joined, from, to))
  }
  const anchored = connect(joined, root, first)
  assert.ok('error' in connectNodes(anchored, root, first))
  assert.ok('error' in connectNodes(anchored, last, root))
  assert.ok('error' in connectNodes(connect(input, 'start', first), first, child))
  assert.ok('error' in connectNodes(connect(input, 'start', first), first, 'end'))
  const cycle = connect(connect(input, child, 'role:b'), 'role:b', first)
  assert.ok('error' in connectNodes(cycle, first, child))
  assert.deepEqual(input, draft(check, dependent))
})

test('输入和交付工作流由端点决定，默认参数交回映射表，显式传参不能静默丢失', () => {
  const row: WorkflowBinding = { ...check, inputs: { test: { source: 'argument' }, amount: { source: 'constant', value: 0 } } }
  const input = draft(row)
  const mapped = { ...check, inputs: { amount: { source: 'constant', value: 0 } } }
  const start = connect(connect(input, first, root), 'start', first)
  assert.deepEqual(start.workflows?.pre, [mapped])
  const end = connect(connect(input, root, first), first, 'end')
  assert.deepEqual(end.workflows?.post, [{ ...mapped, mode: 'review' }])
  const result = connect(connect(input, first, 'end'), child, first)
  assert.deepEqual(result.roles[0].workflows?.post, end.workflows?.post)
  for (const arg of [{ required: true }, { description: '订单号' }]) {
    const explicit = draft({ ...check, inputs: { test: { source: 'argument', ...arg } } })
    assert.ok('error' in connectNodes(connect(explicit, 'start', first), first, root))
    assert.ok('error' in connectNodes(connect(explicit, root, first), first, 'end'))
  }
  assert.deepEqual(input, draft(row))
})

test('既有角色及团队的输入、交付工作流可拆开重连，节点和授权不变', () => {
  for (const stage of ['pre', 'post'] as const) {
    for (const local of [false, true]) {
      const data = draft()
      const owner = local ? data.root_role : data
      owner.workflows = { [stage]: [stage === 'pre' ? check : { ...check, mode: 'review' }, binding('result', stage === 'pre' ? 'reference' : 'keep')] }
      const links = stage === 'pre' ? [['start', first], [first, last], [last, root]] : [[root, first], [first, last], [last, 'end']]
      for (const [from, to] of links) {
        const cut = disconnect(data, from, to)
        assert.deepEqual((local ? cut.root_role : cut).workflows?.[stage], [])
        assert.deepEqual(cut.pending_workflows?.flatMap(row => row.workflows), owner.workflows[stage])
        if (stage === 'post') {
          assert.equal(cut.end_detached, true)
          assert.ok(!graphLayout(cut).links.some(l => l.from === root && l.to === 'end'))
        }
        const reconnected = connect(cut, from, to)
        if (stage === 'post') assert.equal(reconnected.end_detached, false)
        assert.deepEqual(reconnected.workflows, data.workflows)
        assert.deepEqual(reconnected.root_role, data.root_role)
        assert.deepEqual(reconnected.pending_workflows, [])
      }
    }
  }
})

test('同一工作流的两次绑定独立连线与复位，不能用相同应用覆盖先前节点', () => {
  const other = { ...check, id: 'result', version_id: '902' }
  const input = draft(check, other)
  const a = connect(connect(input, root, first), first, child)
  const b = connect(connect(a, last, 'role:b'), root, last)
  assert.deepEqual(b.delegations.map(e => e.workflows), [[check], [other]])
  const cut = disconnect(b, root, first)
  assert.deepEqual(cut.pending_workflows, [{ to: child, workflows: [check] }])
  assert.deepEqual(cut.delegations, [b.delegations[1]])
  assert.deepEqual(removePending(cut, check.id).delegations, [b.delegations[1]])
})

test('保留手动复用、工具权限、旧角色处理和审核约束，拒绝不兼容的处理方式', () => {
  const input = draft()
  input.workflows = { pre: [check], tools: [{ ...binding('tool', 'tool'), role_ids: ['b'] }],
    manual: [{ ...binding('menu', 'direct'), app_id: check.app_id, reuse_from: check.id }] }
  assert.ok('error' in disconnectNodes(input, 'start', first))
  assert.ok('error' in disconnectNodes(input, root, 'binding:tool'))
  assert.ok('error' in disconnectNodes(input, root, 'binding:menu'))
  assert.ok('error' in connectNodes(input, root, 'binding:tool'))
  input.roles[0].workflows = { pre: [binding('old')] }
  input.delegations = [{ from: 'root', to: 'a', workflows: [binding('last')] }]
  assert.ok('error' in disconnectNodes(input, 'binding:old', child))
  const detached = disconnect(input, 'binding:last', 'binding:old')
  assert.deepEqual(detached.roles, input.roles)
  assert.deepEqual(connect(detached, 'binding:last', child).delegations, input.delegations)
  for (const row of [binding('check', 'append'), binding('check', 'context')]) {
    const half = connect(draft(row), root, first)
    assert.ok('error' in connectNodes(half, first, row.mode === 'append' ? child : 'end'))
  }
  const early = connect(connect(draft(check, binding('result')), root, first), first, last)
  assert.ok('error' in connectNodes(early, last, 'end'))
})

test('角色连接检查授权、重复目标、循环、深度和数量，引用角色仅能接收任务', () => {
  const input = draft(check)
  input.roles.push(role('c'))
  const connected = connect(connect(input, root, child), child, 'role:c')
  for (const [from, to] of [['missing', 'c'], ['a', 'missing'], ['a', 'a'], ['a', 'root'], ['root', 'a'], ['c', 'a']]) {
    assert.ok('error' in connectRoles(connected, from, to))
  }
  input.limits = { ...input.limits, max_children: 1, max_depth: 1 }
  const direct = connect(input, root, child)
  assert.ok('error' in connectRoles(direct, 'root', 'c'))
  assert.ok('error' in connectRoles(direct, 'a', 'b'))
  assert.ok('error' in connectNodes(connect(direct, child, first), first, 'role:b'))
  assert.ok('error' in connectNodes(connect(direct, root, first), first, 'role:c'))
  input.roles[0].app_id = 'other'
  assert.ok('error' in connectNodes(input, child, first))
  assert.ok('error' in connectNodes(input, child, 'role:c'))
  assert.ok('draft' in connectNodes(connect(input, root, first), first, child))
})

test('同一角色各条自动分支有类型冲突时拒绝连接，保持未完成节点', () => {
  const inputs = { test: { source: 'argument' as const } }
  const input = connect(draft({ ...check, inputs }), root, first)
  input.delegations = [{ from: 'root', to: 'a', workflows: [{ ...binding('second'), inputs }] }]
  const specs: WorkflowSpec[] = [
    { app_id: check.id, name: '订单', version_id: '901', current: true, inputs: [{ name: 'test', type: 'string' }] },
    { app_id: 'second', name: '金额', version_id: '901', current: true, inputs: [{ name: 'test', type: 'float' }] },
  ]
  const before = structuredClone(input)
  const result = connectNodes(input, first, 'role:b', specs)
  assert.ok('error' in result)
  assert.match(result.error, /test.*类型冲突/)
  assert.deepEqual(input, before)
  const separate = ok(setLinkTrigger(input, root, first, 'on_demand'))
  const ready = ok(connectNodes(separate, first, 'role:b', specs))
  assert.equal(ready.delegations[1].trigger, 'on_demand')
  assert.ok('error' in setLinkTrigger(ready, root, first, 'sequence', '', specs))
  const mixed = connect(draft({ ...check, inputs }, { ...binding('second'), inputs }), first, 'binding:second')
  const pending = ok(connectNodes(mixed, root, first, specs, 'on_demand'))
  assert.ok('error' in connectNodes(pending, 'binding:second', child, specs))
})

test('待连接节点总数和串行限制，已接通的节点不计入待连接数量', () => {
  const data = draft(check)
  const list = Array.from({ length: 64 }, (_, i) => binding('row' + i))
  data.pending_workflows!.push({ from: root, workflows: list })
  assert.ok('error' in connectNodes(data, 'binding:row63', first))
  const filled = draft(...Array.from({ length: 256 }, (_, i) => binding('pending' + i)))
  filled.delegations = [{ from: 'root', to: 'a', workflows: [check] }]
  assert.ok('error' in disconnectNodes(filled, root, first))
  assert.ok('draft' in disconnectNodes(removePending(filled, 'pending0'), root, first))
})

test('删除中间卡片不会连接两侧，删除角色只清理对应待连锚点，保留其余节点和坐标', () => {
  const middle = binding('middle')
  const input = draft()
  input.pending_workflows = [{ from: root, workflows: [check, middle, dependent] },
    { to: root, workflows: [binding('prior')] }, { from: child, workflows: [binding('other')] }]
  input.layout = { [first]: pos, 'binding:middle': pos, [last]: pos, a: pos }
  const before = structuredClone(input)
  const cut = removePending(input, 'middle')
  assert.deepEqual(cut.pending_workflows?.slice(0, 2), [{ from: root, workflows: [check] }, { workflows: [dependent] }])
  assert.deepEqual(cut.layout, { [first]: pos, [last]: pos, a: pos })
  assert.equal(removePending(cut, 'missing'), cut)
  const detached = detachRole(cut, 'root')
  assert.deepEqual(detached.pending_workflows, [{ workflows: [check] }, { workflows: [dependent] },
    { workflows: [binding('prior')] }, { from: child, workflows: [binding('other')] }])
  assert.equal(detachRole(detached, 'root'), detached)
  assert.deepEqual(input, before)
})

test('清理失效坐标不误删同名角色、共享工具、菜单、连线、待连接工作流和角色节点', () => {
  const input = draft(binding('pending'))
  input.delegations = [{ from: 'root', to: 'a', workflows: [check] }]
  input.workflows = { manual: [binding('menu', 'agent')], tools: [binding('shared', 'tool')] }
  input.roles[0].workflows = { pre: [binding('a')], tools: [binding('local', 'tool')] }
  const keep = ['terminal:start', 'terminal:end', 'root', 'a', 'binding:a', first, 'binding:menu', 'binding:shared', 'binding:local', 'binding:pending']
  input.layout = Object.fromEntries([...keep, 'deleted', 'binding:deleted', 'binding:b'].map(key => [key, pos]))
  const cleaned = cleanLayout(input)
  assert.deepEqual(Object.keys(cleaned.layout), keep)
  assert.equal(cleanLayout(cleaned), cleaned)
  assert.equal(Object.keys(input.layout).length, keep.length + 3)
})

test('手动调用跟随同一节点切换模式、拆分重连，移除来源时明确清空最后一项', () => {
  const input = draft(lookup)
  const menu = [{ ...binding('chat', 'direct'), app_id: lookup.app_id, source_binding_id: lookup.id }]
  input.workflows = { manual: menu }
  input.layout = { [first]: pos, 'binding:chat': pos }
  const tool = cleanLayout(ok(connectNodes(input, child, first, [], 'on_demand')))
  const pending = cleanLayout(ok(setLinkTrigger(tool, child, first, 'sequence')))
  const branch = cleanLayout(connect(pending, first, 'role:b'))
  const detached = cleanLayout(disconnect(branch, child, first))
  const reconnected = cleanLayout(connect(detached, child, first))
  for (const data of [tool, pending, branch, detached, reconnected]) {
    assert.equal(data.workflows?.manual, menu)
    assert.deepEqual(data.layout, { [first]: pos })
    assert.equal(nodeRemoval(data, 'binding:chat'), undefined)
    const removal = nodeRemoval(data, first)!
    assert.match(removal.description, /关闭.*手动调用/)
    assert.deepEqual(removal.draft.workflows?.manual, [])
    assert.deepEqual(removal.draft.layout, {})
  }
  assert.deepEqual(cleanLayout({ ...tool, roles: [role('a'), role('b')] }).workflows?.manual, [])
  assert.equal(input.workflows.manual, menu)
  assert.equal(input.layout['binding:chat'], pos)
})

test('删除角色同步撤销失效来源的手动调用，保留同应用的独立入口、其他授权和待连节点', () => {
  const local = { ...binding('local', 'tool'), app_id: check.app_id }
  const input = draft()
  input.roles[0].workflows = { tools: [local] }
  input.delegations = [{ from: 'root', to: 'a', workflows: [check] }]
  input.pending_workflows = [{ from: child, workflows: [{ ...lookup, id: 'pending' }] }]
  const manual = (id: string) => ({ ...binding('chat-' + id, 'agent'), app_id: check.app_id, source_binding_id: id })
  const kept = [{ ...binding('standalone', 'direct'), app_id: check.app_id }, manual('shared'), manual('pending')]
  input.workflows = {
    tools: [{ ...local, id: 'shared', role_ids: ['a', 'b'] }, { ...local, id: 'only', role_ids: ['a'] }],
    manual: [...kept, manual('only'), manual('local'), manual(check.id)],
  }
  const removal = nodeRemoval(input, child)!
  assert.match(removal.description, /关闭.*手动调用/)
  assert.deepEqual(removal.draft.workflows?.manual, kept)
  assert.equal(cleanLayout(removal.draft), removal.draft)
  assert.doesNotMatch(nodeRemoval(input, 'role:b')!.description, /关闭.*手动调用/)
  assert.deepEqual(nodeRemoval(input, 'role:b')!.draft.workflows?.manual, input.workflows.manual)
})

test('删除预览保护主角色、端点和失效目标，删除子角色只清理其委派、授权和失效坐标', () => {
  const input = draft()
  input.roles[0].workflows = { tools: [binding('local', 'tool')] }
  input.workflows = { tools: [
    { ...binding('shared', 'tool'), role_ids: ['a', 'b'] }, { ...binding('only', 'tool'), role_ids: ['a'] },
  ] }
  input.delegations = [
    { from: 'root', to: 'a', workflows: [check] }, { from: 'a', to: 'b', workflows: [dependent] },
    { from: 'root', to: 'b', trigger: 'sequence' },
  ]
  input.pending_workflows = [{ from: child, workflows: [binding('loose')], trigger: 'on_demand' }]
  const keep = ['terminal:end', 'root', 'b', 'binding:shared', 'binding:loose']
  input.layout = Object.fromEntries([...keep, 'a', 'binding:local', 'binding:only', first, last].map(id => [id, pos]))
  const before = structuredClone(input)
  for (const key of [root, 'start', 'end', 'role:unknown', 'binding:unknown', 'a']) assert.equal(nodeRemoval(input, key), undefined)
  const removal = nodeRemoval(input, child)!
  assert.equal(removal.roleId, 'a')
  assert.match(removal.description, /「a」.*委派连线/)
  assert.deepEqual(removal.draft.roles, [input.roles[1]])
  assert.deepEqual(removal.draft.delegations, [input.delegations[2]])
  assert.deepEqual(removal.draft.workflows?.tools, [{ ...binding('shared', 'tool'), role_ids: ['b'] }])
  assert.deepEqual(removal.draft.pending_workflows, [{ trigger: 'on_demand', workflows: [binding('loose')] }])
  assert.deepEqual(Object.keys(removal.draft.layout), keep)
  assert.deepEqual(input, before)
  input.roles[1].app_id = 'published'
  assert.match(nodeRemoval(input, 'role:b')!.description, /不会删除被引用的智能体/)
})

test('移除工作流按绑定标识定位，覆盖所有者、手动菜单、共享授权和待连片段，不影响其他卡片', () => {
  const input = draft()
  const row = (id: string) => ({ ...lookup, id })
  input.workflows = { pre: [row('entry')], post: [row('submit')], manual: [{ ...row('menu'), mode: 'agent' }],
    tools: [{ ...row('shared'), mode: 'tool', role_ids: ['a', 'b'] }] }
  input.root_role.workflows = { pre: [row('prepare')], post: [row('finish')], tools: [{ ...row('tool'), mode: 'tool' }] }
  input.roles[0].workflows = { pre: [row('localIn')], post: [row('localOut')], tools: [binding('local', 'tool')] }
  input.pending_workflows = [{ from: root, trigger: 'on_demand', workflows: [row('one'), row('two'), row('three')] }]
  const keys = graphLayout(input).nodes.filter(n => n.binding).map(n => n.key).sort()
  input.layout = Object.fromEntries(keys.map(key => [key, pos]))
  const before = structuredClone(input)
  for (const key of keys) {
    const removal = nodeRemoval(input, key)!
    assert.equal(removal.roleId, undefined)
    assert.equal(removal.confirmText, '移除节点')
    assert.deepEqual(Object.keys(removal.draft.layout), keys.filter(k => k !== key))
    assert.deepEqual(graphLayout(removal.draft).nodes.filter(n => n.binding).map(n => n.key).sort(), keys.filter(k => k !== key))
  }
  assert.deepEqual(nodeRemoval(input, 'binding:two')!.draft.pending_workflows, [
    { from: root, trigger: 'on_demand', workflows: [row('one')] }, { workflows: [row('three')] },
  ])
  assert.deepEqual(nodeRemoval(input, 'binding:shared')!.draft.workflows?.tools, [])
  assert.deepEqual(nodeRemoval(input, 'binding:local')!.draft.roles[0].workflows?.tools, [])
  assert.deepEqual(input, before)
})

test('删除分支内的工作流保留原触发方式和参数引用，最后一步移除后提示直接委派规则', () => {
  for (const trigger of ['sequence', 'on_demand', undefined] as const) {
    const input = draft()
    input.delegations = [{ from: 'root', to: 'a', trigger, workflows: [check, dependent], description: '核验后再处理' }]
    const middle = nodeRemoval(input, first)!
    assert.deepEqual(middle.draft.delegations, [{ ...input.delegations[0], workflows: [dependent] }])
    assert.match(brokenReference(middle.draft), /引用/)
    const final = nodeRemoval(middle.draft, last)!
    assert.match(final.description, trigger === 'sequence' ? /直接启动/ : /按需直接委派/)
    assert.deepEqual(final.draft.delegations, [{ ...input.delegations[0], workflows: [] }])
    assert.equal(input.delegations[0].workflows?.length, 2)
  }
})
