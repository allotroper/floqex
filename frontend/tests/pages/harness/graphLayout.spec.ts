import assert from 'node:assert/strict'
import test from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import type { HarnessDraft, Role, WorkflowBinding } from '@/api/harness'
import { disconnectedNodes, graphLayout, levels, type Box } from '@/pages/harness/graphLayout'
import { GraphNodeCard } from '@/pages/harness/GraphNodeCard'
import RoleGraph from '@/pages/harness/RoleGraph'
import { menuOffset } from '@/components/CanvasContextMenu'
import BoardContextMenu, { isDeleteKey } from '@/pages/harness/BoardContextMenu'

function role(id: string): Role {
  return { id, name: id, required: true, prompt: '', provider_id: '1', model_id: '2' }
}
function step(id: string): WorkflowBinding {
  return { id, app_id: 'app', version_id: '305', name: '资料处理', mode: 'reference' }
}
function draft(): HarnessDraft {
  return {
    root_role: role('root'), roles: [role('worker')], delegations: [{ from: 'root', to: 'worker' }],
    layout: {}, revision: 1, limits: { max_children: 4, max_depth: 4, max_steps: 64 }, failure_policy: 'required',
  }
}
function mixed() {
  const data = draft()
  data.workflows = {
    pre: [step('one'), step('two')], post: [step('reply')],
    manual: [{ ...step('menu'), mode: 'direct' }],
    tools: [{ ...step('shared'), role_ids: ['root', 'worker'] }],
  }
  data.root_role.workflows = { pre: [step('before')], post: [step('after')] }
  data.roles[0].workflows = { pre: [step('read')], post: [step('check')], tools: [step('private')] }
  return data
}
function overlaps(a: Box, b: Box) {
  return a.x < b.x + b.w && b.x < a.x + a.w && a.y < b.y + b.h && b.y < a.y + a.h
}

function assertPlacement(graph: ReturnType<typeof graphLayout>) {
  for (const link of graph.links) {
    const source = graph.nodes.find(n => n.key === link.from)!
    const target = graph.nodes.find(n => n.key === link.to)!
    assert.ok(link.path.startsWith('M' + (source.x + source.w) + ' ' + (source.y + source.h / 2)), link.from)
    assert.ok(link.path.endsWith(' ' + (target.y + target.h / 2)) || link.path.endsWith('H' + target.x), link.to)
    assert.doesNotMatch(link.path, /NaN|Infinity/)
  }
  const boxes = graph.nodes
  for (const [index, box] of boxes.entries()) {
    assert.ok(box.x + box.w <= graph.width && box.y + box.h <= graph.height)
    assert.ok(boxes.slice(index + 1).every(other => !overlaps(box, other)), 'overlap at ' + box.x + ', ' + box.y)
  }
}

test('空白团队只显示开始、主角色和结束，默认路径无插入按钮', () => {
  const data = draft()
  data.roles = []
  data.delegations = []
  const graph = graphLayout(data)
  assert.deepEqual(graph.nodes.map(n => n.key).sort(), ['end', 'role:root', 'start'])
  assert.deepEqual(graph.links.map(l => [l.from, l.to]), [['start', 'role:root'], ['role:root', 'end']])
  assert.deepEqual(graph.links.filter(l => l.removable).map(l => [l.from, l.to]), [['role:root', 'end']])
  assertPlacement(graph)
})

test('开放手动调用只标记来源卡，不新增连线或移动其他节点，保留独立手动入口', () => {
  const data = mixed()
  data.delegations[0].workflows = [step('handoff')]
  data.pending_workflows = [{ workflows: [step('loose')] }]
  const before = graphLayout(data)
  for (const id of ['one', 'read', 'check', 'shared', 'private', 'handoff', 'loose']) {
    data.workflows!.manual!.push({ ...step('menu-' + id), mode: 'direct', source_binding_id: id })
  }
  const graph = graphLayout(data)
  assert.deepEqual(graph.links, before.links)
  assert.deepEqual(graph.nodes.map(n => [n.key, n.x, n.y]), before.nodes.map(n => [n.key, n.x, n.y]))
  assert.deepEqual(graph.nodes.filter(n => n.target.stage === 'manual').map(n => n.key), ['binding:menu'])
  for (const row of data.workflows!.manual!.slice(1)) {
    const node = graph.nodes.find(n => n.key === 'binding:' + row.source_binding_id)!
    assert.equal(node.target.manualBindingId, row.id)
    assert.match(renderToStaticMarkup(createElement(GraphNodeCard, { draft: data, node, specs: [] })), / · 手动/)
  }
})

test('手动直出点亮来源卡，不点亮按需工具、委派或主角色的交付连线', () => {
  for (const kind of ['tool', 'handoff'] as const) {
    const data = draft()
    if (kind === 'tool') data.roles[0].workflows = { tools: [{ ...step('source'), mode: 'tool' }] }
    else data.delegations[0].workflows = [step('source')]
    data.workflows = { manual: [{ ...step('chat'), mode: 'direct', source_binding_id: 'source' }] }
    const html = renderToStaticMarkup(createElement(RoleGraph, {
      draft: data, specs: [], selected: 'root', debug: true, disabled: false,
      onRemove() {}, onChange() {}, onArrange() {}, onEdit() {}, onAddRole() {}, onAddWorkflow() {}, onPending() {}, onDebug() {}, onSelect() {},
      run: {
        run_id: '1', origin: 'debug', conversation_id: '', version_id: 'draft-1', status: 'succeeded',
        query: '', answer: '', error_code: '', revision: 1, last_seq: 1,
        steps: [{ position: 0, kind: 'workflow', status: 'succeeded', task_id: 'root', parent_id: '', node_id: 'source', node_role_id: 'root', role_name: 'root',
          workflow: { phase: 'manual', binding_id: 'chat', name: '资料处理', version_id: '305' } }],
      },
    }))
    assert.match(html, /data-key="binding:source" data-state="succeeded"/)
    assert.match(html, /手动 · 已完成/)
    assert.doesNotMatch(html, /data-key="binding:chat"|data-lit="true"/)
  }
})

test('画布支持端口连线和断开，开始、结束、角色和工作流都可以拖动，调试中没有编辑入口', () => {
  const data = draft()
  data.delegations[0].workflows = [{ ...step('one'), name: '核验' }]
  const props = {
    draft: data, specs: [], selected: 'root', debug: false, disabled: false,
    onRemove() {}, onChange() {}, onArrange() {}, onEdit() {}, onAddRole() {}, onAddWorkflow() {}, onPending() {}, onDebug() {}, onSelect() {},
  }
  const edit = renderToStaticMarkup(createElement(RoleGraph, props))
  assert.match(edit, /aria-label="添加节点"/)
  assert.match(edit, /aria-label="从「root」连接"/)
  assert.match(edit, /aria-label="连接到「核验」"/)
  assert.match(edit, /aria-label="从「核验」连接"/)
  assert.match(edit, /aria-label="断开「核验 → worker」"/)
  assert.match(edit, /aria-label="设置连线「root → 核验」"/)
  assert.match(edit, /aria-label="断开「root → 结束」"/)
  assert.match(edit, /data-from="role:worker" data-to="role:root"/)
  assert.doesNotMatch(edit, /断开「worker → root」|data-from="role:worker" data-to="end"/)
  assert.doesNotMatch(edit, /rg-slot|插入工作流/)
  assert.equal(edit.match(/data-draggable="true"/g)?.length, 5)
  assert.equal(edit.match(/aria-keyshortcuts="Backspace Delete"/g)?.length, 2)
  for (const key of ['role:worker', 'binding:one']) {
    assert.match(edit, new RegExp('data-key="' + key + '"[^>]+aria-keyshortcuts="Backspace Delete"'))
  }
  assert.doesNotMatch(renderToStaticMarkup(createElement(RoleGraph, { ...props, disabled: true })), /aria-keyshortcuts/)
  assert.doesNotMatch(edit, /前置|后置|手动调用|多角色共享工具/)
  const debug = renderToStaticMarkup(createElement(RoleGraph, { ...props, debug: true, run: {
    run_id: '1', origin: 'debug', conversation_id: '', version_id: 'draft-1', status: 'running',
    query: '', answer: '', error_code: '', revision: 1, last_seq: 1, steps: [],
  } }))
  assert.match(debug, /调试路径/)
  assert.doesNotMatch(debug, /aria-keyshortcuts/)
  assert.doesNotMatch(debug, /添加节点|插入工作流|从「root」连接|data-draggable="true"/)
})

test('旧委派关系保留按需分支，引用角色不提供内部插槽，断开的角色仍能拖动', () => {
  const data = draft()
  data.roles[0].app_id = 'published'
  data.roles.push(role('detached'))
  const graph = graphLayout(data)
  assert.equal(graph.nodes.find(n => n.key === 'role:worker')!.target.reference, true)
  assert.equal(graph.nodes.find(n => n.key === 'role:detached')!.layoutId, 'detached')
  assert.ok(graph.links.filter(l => l.from === 'role:worker').every(l => !l.removable))
  assert.ok(graph.links.find(l => l.kind === 'delegate')?.conditional)
  assert.ok(graph.links.find(l => l.from === 'role:worker' && l.to === 'role:root')?.returning)
  assert.deepEqual(data.layout, {})
  assertPlacement(graph)
})

test('两个校验节点依次连接上下游，子角色自动返回主角色，由主角色连接结束', () => {
  const data = draft()
  data.delegations[0].workflows = ['check1', 'check2'].map(id => ({
    ...step(id), mode: 'validate', passed_field: 'passed', inputs: { order_id: { source: 'argument' } },
  }))
  const graph = graphLayout(data)
  const keys = ['start', 'role:root', 'binding:check1', 'binding:check2', 'role:worker']
  assert.deepEqual(graph.links.filter(l => !l.returning && l.to !== 'end').map(l => [l.from, l.to]),
    keys.slice(1).map((key, i) => [keys[i], key]))
  assert.deepEqual(graph.links.filter(l => l.to === 'end').map(l => l.from), ['role:root'])
  assert.deepEqual(graph.links.filter(l => l.returning).map(l => [l.from, l.to, l.removable]), [['role:worker', 'role:root', false]])
  assert.ok(!graph.links.some(l => l.conditional))
  assert.deepEqual([...graph.nodes].sort((a, b) => a.x - b.x).map(n => n.key), [...keys, 'end'])
  assert.equal(graph.links.filter(l => l.removable).length, 4)
  const node = graph.nodes.find(n => n.key === 'binding:check2')!
  const html = renderToStaticMarkup(createElement(GraphNodeCard, { draft: data, node, specs: [] }))
  assert.match(html, /<span>第 2 步<\/span><span>通过后继续<\/span>/)
  assert.match(html, /title="输入 text · order_id　输出 passed.*<i>入<\/i>order_id<\/span>/)
  assert.doesNotMatch(html, /按需|前置|后置/)
  const model = graph.nodes.find(n => n.key === 'role:root')!
  assert.match(renderToStaticMarkup(createElement(GraphNodeCard, { draft: data, node: model, specs: [] })), /输出后自动流转/)
  assert.deepEqual(data.layout, {})
  assertPlacement(graph)
})

test('审核卡片保留完整版本和处理方式，没有自定义入参时显示正文', () => {
  const data = draft()
  data.workflows = { post: [{ ...step('review'), mode: 'review', version_id: '1234567890', passed_field: 'ok' }] }
  const node = graphLayout(data).nodes.find(n => n.key === 'binding:review')!
  const html = renderToStaticMarkup(createElement(GraphNodeCard, { draft: data, node, specs: [] }))
  assert.match(html, /title="工作流 · 审核结果 · 固定 1234567890"/)
  assert.match(html, /<span>通过后继续<\/span>.*<i>入<\/i>正文<\/span>/)
  assert.doesNotMatch(html, /前置|后置/)
})

test('多父角色各自排序，混合布局、共享输出及旧角色坐标不遮挡卡片', () => {
  const data = mixed()
  data.roles.push(role('finance'), role('target'))
  data.delegations.push({ from: 'root', to: 'finance' }, { from: 'finance', to: 'target' }, { from: 'worker', to: 'target' })
  data.delegations[0].workflows = [step('a'), step('b')]
  data.delegations[2].workflows = [step('c')]
  data.delegations[3].workflows = [step('d'), step('e'), step('f')]
  const manual = { root: { x: 100, y: 100 }, worker: { x: 85, y: 190 }, target: { x: 15, y: 0 } }
  for (const layout of [data.layout, manual]) {
    data.layout = layout
    const graph = graphLayout(data)
    assert.deepEqual(graph.nodes.filter(n => n.target.stage === 'handoff').map(n => [n.target.from, n.target.roleId, n.sequence]), [
      ['root', 'worker', 1], ['root', 'worker', 2], ['finance', 'target', 1],
      ['worker', 'target', 1], ['worker', 'target', 2], ['worker', 'target', 3],
    ])
    assert.equal(graph.links.filter(l => l.kind === 'delegate').length, 10)
    assertPlacement(graph)
  }
})

test('旧版的四类固定阶段按真实执行顺序连接，手动与共享绑定独立显示', () => {
  const data = mixed()
  const graph = graphLayout(data)
  const main = ['start', 'binding:one', 'binding:two', 'binding:before', 'role:root', 'binding:after', 'binding:reply', 'end']
  for (let i = 0; i < main.length - 1; i++) {
    assert.ok(graph.links.some(l => l.from === main[i] && l.to === main[i + 1]))
  }
  const branch = ['role:root', 'binding:read', 'role:worker', 'binding:check', 'role:root']
  for (let i = 0; i < branch.length - 1; i++) {
    assert.ok(graph.links.some(l => l.from === branch[i] && l.to === branch[i + 1]))
  }
  assert.equal(graph.nodes.filter(n => n.key === 'binding:shared').length, 1)
  assert.deepEqual(graph.links.filter(l => l.kind === 'tool').map(l => [l.from, l.to]), [
    ['role:root', 'binding:shared'], ['role:worker', 'binding:shared'], ['role:worker', 'binding:private'],
  ])
  assert.ok(graph.links.find(l => l.kind === 'manual')?.directPath)
  assert.ok(graph.links.filter(l => l.kind === 'tool').every(l => l.removable && l.trigger === 'on_demand'))
  assert.ok(graph.links.filter(l => l.kind === 'manual').every(l => !l.removable))
  assert.deepEqual(data, mixed())
  assertPlacement(graph)
})

test('按需分支仅入口与返回为虚线，内部顺序执行，直连角色可主动选择自动流转', () => {
  const data = draft()
  data.delegations[0] = { from: 'root', to: 'worker', trigger: 'on_demand', description: '需要核实时调用',
    workflows: [step('first'), step('second')] }
  const graph = graphLayout(data)
  const branch = graph.links.filter(l => l.kind === 'delegate' || l.returning)
  assert.deepEqual(branch.map(l => !!l.conditional), [true, false, false, true])
  assert.deepEqual(branch.map(l => l.trigger), ['on_demand', undefined, undefined, undefined])
  assert.equal(branch[0].description, '需要核实时调用')
  const card = () => renderToStaticMarkup(createElement(GraphNodeCard, {
    node: graphLayout(data).nodes.find(n => n.key === 'role:root')!, draft: data, specs: [],
  }))
  assert.doesNotMatch(card(), /输出后自动流转/)
  data.delegations[0] = { from: 'root', to: 'worker', trigger: 'sequence' }
  assert.match(card(), /输出后自动流转/)
  assert.ok(graphLayout(data).links.every(l => !l.conditional))
  data.delegations = []
  data.pending_workflows = [{ from: 'role:root', trigger: 'on_demand', workflows: [step('a'), step('b')] }]
  const pending = graphLayout(data).links.filter(l => l.to.startsWith('binding:'))
  assert.deepEqual(pending.map(l => !!l.conditional), [true, false])
})

test('自动分支分别完成后再汇合到上游角色已有的处理步骤，不从上游角色直达结束', () => {
  const data = mixed()
  data.roles.push(role('other'))
  data.delegations[0].workflows = [step('v1')]
  data.delegations.push({ from: 'root', to: 'other', workflows: [step('v2')] })
  const graph = graphLayout(data)
  const join = graph.links.filter(l => l.returning && l.to === 'role:root')
  assert.deepEqual(join.map(l => l.from), ['binding:check', 'role:other'])
  assert.deepEqual(graph.links.filter(l => l.from === 'role:root' && l.kind === 'sequence').map(l => l.to), ['binding:after'])
  assert.deepEqual(graph.links.filter(l => l.to === 'end').map(l => l.from), ['binding:reply'])
  assert.ok(graph.links.some(l => l.from === 'binding:v1' && l.to === 'binding:read'))
  assertPlacement(graph)
})

test('拖动任一节点不改变其他节点的位置，允许负坐标，预览不写入草稿', () => {
  const data = draft()
  data.delegations[0].workflows = [step('first'), step('second')]
  const initial = graphLayout(data)
  for (const id of ['root', 'binding:first', 'terminal:start', 'terminal:end']) {
    const point = { x: -146, y: -84 }
    const moved = graphLayout(data, { id, point })
    const target = moved.nodes.find(n => n.layoutId === id)!
    assert.deepEqual([target.x, target.y], [-146, -84])
    assert.deepEqual(moved.nodes.filter(n => n.layoutId !== id), initial.nodes.filter(n => n.layoutId !== id))
    assert.ok(moved.links.some((l, i) => l.path !== initial.links[i].path))
    assert.deepEqual(data.layout, {})
    const restored = graphLayout({ ...data, layout: { [id]: point } })
    assert.deepEqual(restored, moved)
    assertPlacement(restored)
  }
})

test('多父角色使用最长路径分列，拒绝角色委派回环', () => {
  const data = draft()
  data.roles.push(role('shared'))
  data.delegations.push({ from: 'root', to: 'shared' }, { from: 'worker', to: 'shared' })
  const roles = [data.root_role, ...data.roles]
  assert.equal(levels(roles, data.delegations)?.get('shared'), 2)
  const graph = graphLayout(data)
  assert.ok(graph.nodes.find(n => n.key === 'role:shared')!.x > graph.nodes.find(n => n.key === 'role:worker')!.x)
  assert.equal(graph.links.filter(l => l.to === 'role:shared').length, 2)
  assert.equal(levels(roles, [...data.delegations, { from: 'shared', to: 'worker' }]), null)
})

test('嵌套的自动分支逐级返回直接上游，结束保持在主路径末端，终端与同名角色坐标独立', () => {
  const data = draft()
  data.roles.push(role('start'), role('end'))
  data.delegations[0].workflows = [step('check')]
  data.delegations.push({ from: 'root', to: 'start' }, { from: 'worker', to: 'end', workflows: [step('verify')] })
  data.roles[2].workflows = { post: [step('review')] }
  const graph = graphLayout(data)
  assert.deepEqual(graph.links.filter(l => l.returning).map(l => [l.from, l.to, l.conditional]), [
    ['role:worker', 'role:root', false], ['role:start', 'role:root', true], ['binding:review', 'role:worker', false],
  ])
  const end = graph.nodes.find(n => n.key === 'end')!
  assert.ok(graph.nodes.every(n => n === end || n.x + n.w < end.x))
  const lane = graph.nodes.filter(n => ['start', 'role:root', 'end'].includes(n.key)).map(n => n.y + n.h / 2)
  assert.equal(new Set(lane).size, 1)
  assert.equal(new Set(graph.nodes.map(n => n.layoutId)).size, graph.nodes.length)
  assert.deepEqual(graphLayout({ ...data, end_detached: true }).nodes, graph.nodes)
  assertPlacement(graph)
})

test('画布卡片展示角色公开 ID、工作流自定义 ID 和起止节点 ID，不改写内部连线', () => {
  const data = mixed()
  data.roles[0].node_id = 'fact_check'
  data.workflows!.pre![0].node_id = 'normalize'
  data.roles[0].name = '审校'
  const graph = graphLayout(data)
  for (const [key, id] of [
    ['start', 'start'], ['end', 'end'], ['role:root', 'root'],
    ['role:worker', 'fact_check'], ['binding:one', 'normalize'], ['binding:shared', 'shared'],
  ]) {
    const node = graph.nodes.find(n => n.key === key)!
    const html = renderToStaticMarkup(createElement(GraphNodeCard, { node, draft: data, specs: [] }))
    assert.ok(html.includes(`<code title="${id}">${id}</code>`), key)
  }
  assert.deepEqual(data.delegations, [{ from: 'root', to: 'worker' }])
})

test('节点展示版本及输入输出字段，隐藏阶段术语和映射数据', () => {
  const data = mixed()
  data.workflows!.pre![0].inputs = { invoice: { source: 'constant', value: 'private data' } }
  const node = graphLayout(data).nodes.find(n => n.key === 'binding:one')!
  const html = renderToStaticMarkup(createElement(GraphNodeCard, {
    draft: data, node, specs: [{ app_id: 'app', version_id: '305', name: '处理', current: true,
      outputs: [{ name: 'passed', type: 'bool' }] }],
  }))
  for (const label of ['工作流', '必需', '仅供后续引用', '固定 305', 'invoice', 'passed']) assert.ok(html.includes(label))
  assert.doesNotMatch(html, /前置|后置|private data/)
})

test('工具卡片只显示需智能体填写的参数名，按需调用与固定执行明确区分', () => {
  const data = mixed()
  data.roles[0].workflows!.tools![0].inputs = {
    test: { source: 'argument', required: true, description: '订单编号' },
    text: { source: 'current' }, internal: { source: 'constant', value: 'hidden-constant' },
  }
  const node = graphLayout(data).nodes.find(n => n.key === 'binding:private')!
  const html = renderToStaticMarkup(createElement(GraphNodeCard, { draft: data, node, specs: [] }))
  assert.match(html, /按需.*工具调用 · worker.*智能体传参 test/s)
  assert.doesNotMatch(html, /必需|订单编号|internal|hidden-constant|\btext\b/)
})

test('未连线角色和工作流独立呈现，连了一端的片段没有隐式补线', () => {
  const data = draft()
  data.delegations = []
  data.pending_workflows = [
    { workflows: [step('isolated')] },
    { from: 'role:root', workflows: [step('one'), step('two')] },
    { to: 'role:worker', workflows: [step('three')] },
  ]
  const graph = graphLayout(data)
  const isolated = graph.nodes.find(n => n.key === 'binding:isolated')!
  assert.ok(isolated.pending)
  assert.match(renderToStaticMarkup(createElement(GraphNodeCard, { draft: data, node: isolated, specs: [] })), /待连接/)
  assert.ok(graph.links.every(l => l.from !== isolated.key && l.to !== isolated.key))
  assert.deepEqual(graph.links.filter(l => l.removable).map(l => [l.from, l.to]), [
    ['role:root', 'end'], ['role:root', 'binding:one'], ['binding:one', 'binding:two'], ['binding:three', 'role:worker'],
  ])
  assert.deepEqual(disconnectedNodes(data).map(n => n.key),
    ['role:worker', 'binding:isolated', 'binding:one', 'binding:two', 'binding:three'])
  assertPlacement(graph)
})

test('局部已连线的独立角色组仍须从主角色可达，手动菜单和工具不算未连接节点', () => {
  const data = mixed()
  data.roles.push(role('child'))
  data.delegations = [{ from: 'worker', to: 'child' }]
  assert.deepEqual(disconnectedNodes(data).map(n => n.key), ['role:worker', 'role:child'])
  data.delegations.push({ from: 'root', to: 'worker' })
  assert.deepEqual(disconnectedNodes(data), [])
})

test('右键菜单区分空白处、可删除卡片和固定节点，在边缘向内展开', () => {
  const origin = {} as HTMLElement
  const target = { x: 280, y: 182, point: { x: -16, y: 48 }, origin }
  const props = { target, full: false, add: assert.fail, remove: assert.fail, close: assert.fail }
  const html = renderToStaticMarkup(createElement(BoardContextMenu, props))
  assert.match(html, /role="menu".*添加节点.*添加角色.*添加工作流/s)
  assert.doesNotMatch(html, /删除节点/)
  const limit = renderToStaticMarkup(createElement(BoardContextMenu, { ...props, full: true }))
  assert.match(limit, /disabled="".*添加角色.*已达上限/s)
  const node = { key: 'role:worker', name: '撰稿人', removable: true }
  const card = renderToStaticMarkup(createElement(BoardContextMenu, { ...props, target: { ...target, node } }))
  assert.match(card, /撰稿人.*删除节点/s)
  assert.doesNotMatch(card, /添加角色|添加工作流/)
  const fixed = renderToStaticMarkup(createElement(BoardContextMenu, { ...props,
    target: { ...target, node: { key: 'end', name: '结束', removable: false } } }))
  assert.match(fixed, /disabled="".*固定节点，无法删除/s)
  assert.doesNotMatch(fixed, /删除节点/)
  assert.equal(menuOffset(20, 188, 300), 20)
  assert.equal(menuOffset(280, 188, 300), 92)
  assert.equal(menuOffset(1, 188, 300), 6)
  assert.equal(menuOffset(182, 105, 200), 77)
})

test('节点退格与 Delete 仅接收焦点本身的单次按键，忽略输入法、子控件与组合键', () => {
  const event = { key: 'Backspace', nativeEvent: { isComposing: false }, target: {}, currentTarget: {} }
  event.currentTarget = event.target
  const accepts = (patch: object) => isDeleteKey({ ...event, ...patch } as Parameters<typeof isDeleteKey>[0])
  assert.ok(accepts({}))
  assert.ok(accepts({ key: 'Delete' }))
  for (const key of ['defaultPrevented', 'repeat', 'ctrlKey', 'metaKey', 'altKey', 'shiftKey']) {
    assert.equal(accepts({ [key]: true }), false)
  }
  assert.equal(accepts({ key: 'Escape' }), false)
  assert.equal(accepts({ target: {} }), false)
  assert.equal(accepts({ nativeEvent: { isComposing: true } }), false)
})
