import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { HarnessDraft, Role, WorkflowBinding, WorkflowSpec } from '@/api/harness'
import { priorAt } from '@/pages/harness/WorkflowEditor'
import WorkflowNodeInspector, { placeNode, type NodeEdit } from '@/pages/harness/WorkflowNodeInspector'

const spec: WorkflowSpec = {
  app_id: '1', version_id: '2', current: true, name: '核对',
  outputs: [{ name: 'passed', type: 'bool' }, { name: 'payload', type: 'object' }],
}
function step(id: string): WorkflowBinding {
  return { id, app_id: spec.app_id, version_id: spec.version_id, name: id, mode: 'reference' }
}
function role(id: string): Role {
  return { id, name: id, prompt: '', required: true, provider_id: '1', model_id: '2',
    workflows: { pre: [step(id + '-first')], post: [{ ...step(id + '-last'), mode: 'keep' }] } }
}
function fixture(): HarnessDraft {
  return {
    revision: 3, root_role: role('root'), roles: [role('worker')], delegations: [{ from: 'root', to: 'worker' }],
    failure_policy: 'required', limits: { max_children: 4, max_depth: 3, max_steps: 32 }, layout: {},
    workflows: { pre: [step('a'), step('b'), step('c')], post: [{ ...step('d'), mode: 'keep' }],
      tools: [{ ...step('tool'), mode: undefined, role_ids: ['worker'] }],
      manual: [{ ...step('menu'), mode: 'direct', allow_switch: true }] },
  }
}
function ids(rows: WorkflowBinding[]) {
  return rows.map(row => row.id)
}
function panel(edit: NodeEdit, draft = fixture(), disabled = false, items = [spec]) {
  return renderToStaticMarkup(<WorkflowNodeInspector onRemove={() => assert.fail()} edit={edit} draft={draft} disabled={disabled}
    catalog={{ items, loading: false, error: '', retry() {} }} change={() => assert.fail()} close={() => assert.fail()} />)
}

test('节点插入和移动以应用后的数组下标为准，编辑副本不会修改原草稿', () => {
  const draft = fixture()
  const rows = draft.workflows!.pre!
  assert.deepEqual(ids(placeNode(rows, step('new'), 1)), ['a', 'new', 'b', 'c'])
  assert.deepEqual(ids(placeNode(rows, step('new'), 3)), ['a', 'b', 'c', 'new'])
  const moved = placeNode(rows, { ...rows[0], name: '改名' }, 2)
  assert.deepEqual(ids(moved), ['b', 'c', 'a'])
  assert.equal(moved[2].name, '改名')
  assert.deepEqual(ids(placeNode(rows, rows[2], 0)), ['c', 'a', 'b'])
  assert.deepEqual(draft, fixture())
})

test('插入和移动只能引用目标位置之前的输出，保留角色任务和共享权限边界', () => {
  const draft = fixture()
  assert.deepEqual(priorAt(draft, undefined, 'pre', 'new', 0), [])
  assert.deepEqual(ids(priorAt(draft, undefined, 'pre', 'new', 1)), ['a'])
  assert.deepEqual(ids(priorAt(draft, undefined, 'pre', 'a', 2)), ['b', 'c'])
  assert.deepEqual(ids(priorAt(draft, undefined, 'pre', 'c', 1)), ['a'])
  assert.deepEqual(ids(priorAt(draft, draft.root_role, 'pre', 'new', 0)), ['a', 'b', 'c'])
  assert.deepEqual(ids(priorAt(draft, draft.roles[0], 'post', 'new', 0)), ['worker-first'])
  assert.deepEqual(ids(priorAt(draft, undefined, 'post', 'new', 0)), ['a', 'b', 'c', 'root-first', 'root-last'])
  assert.deepEqual(ids(priorAt(draft, undefined, 'manual', 'menu', 0)), ['a', 'b', 'c', 'root-first'])
  assert.deepEqual(priorAt(draft, undefined, 'tools', 'tool', 0), [])
})

test('节点面板直接显示绑定表单、插入位置和结构化输出，手动和共享节点显示对应设置', () => {
  const add = panel({ stage: 'pre', index: 1 })
  assert.match(add, /插入位置 2 \/ 4/)
  assert.doesNotMatch(add, /固定前置|作为工具调用/)
  assert.doesNotMatch(panel({ stage: 'post', roleId: 'worker' }), /固定后置|作为工具调用/)
  assert.doesNotMatch(panel({ stage: 'manual' }), /作为工具调用/)
  assert.doesNotMatch(panel({ stage: 'tools', roleId: 'worker' }), /固定前置|固定后置/)
  assert.doesNotMatch(add, /<dialog|移除工作流节点/)
  const html = panel({ stage: 'pre', bindingId: 'b' })
  assert.match(html, /位置 2 \/ 3/)
  assert.match(html, /显示名称.*节点 ID.*id="he-node-id"[^>]*value="b".*输入映射/s)
  assert.equal(html.match(/显示名称/g)?.length, 1)
  const custom = fixture()
  custom.workflows!.pre![1].node_id = 'verify'
  assert.match(panel({ stage: 'pre', bindingId: 'b' }, custom), /id="he-node-id"[^>]*value="verify"/)
  assert.match(html, /移除工作流节点.*输入映射.*返回内容.*passed.*payload.*取消.*应用节点/s)
  assert.match(panel({ stage: 'manual', bindingId: 'menu' }), /允许用户切换处理方式.*复用上游结果/s)
  assert.match(panel({ stage: 'tools', bindingId: 'tool' }), /允许调用的角色.*root.*worker/s)
  assert.match(panel({ stage: 'post', roleId: 'worker', bindingId: 'worker-last' }, fixture(), true), /<fieldset[^>]+disabled/)
})

test('工作流名称旁的配置默认收起，输入映射先展开，示例和其他设置分组收起', () => {
  const draft = fixture()
  const edit = { stage: 'tools', bindingId: 'tool' } as const
  const pinned = panel(edit, draft)
  assert.match(pinned, /核对.*aria-label="配置发布版本" aria-expanded="false".*固定版本 · 2/s)
  assert.doesNotMatch(pinned, /id="hw-version"|刷新版本列表|未声明自定义参数|hw-binding-views/)
  const groups = [...pinned.matchAll(/<h3><button[^>]*aria-expanded="(true|false)"[^>]*>.*?<\/svg>([^<]*)<small/g)]
  assert.deepEqual(groups.map(([, open, title]) => [title, open]), [
    ['输入映射', 'true'], ['调用参数示例', 'false'], ['执行设置', 'false'], ['返回内容', 'false'],
  ])
  const row = draft.workflows!.tools![0]
  row.follow_latest = true
  delete row.version_id
  const latest = panel(edit, draft)
  assert.match(latest, /配置发布版本.*aria-expanded="false".*跟随最新发布版本/s)
  assert.doesNotMatch(latest, /固定版本|id="hw-version"/)
})

test('所选版本失效时展开发布版本供修复，保留原草稿，禁止将失效版本当成最新版本', () => {
  const draft = fixture()
  const html = panel({ stage: 'pre', bindingId: 'a' }, draft, false, [{ ...spec, version_id: '3' }])
  assert.match(html, /配置发布版本.*aria-expanded="true".*刷新版本列表.*id="hw-version".*版本不可用.*所选版本不可用/s)
  assert.doesNotMatch(html, /输入映射|执行设置/)
  assert.deepEqual(draft, fixture())
})

test('角色调用与对话手动调用在节点上分开设置，默认关闭，不根据工作流名称推断权限', () => {
  const draft = fixture()
  for (const [stage, bindingId] of [['pre', 'a'], ['post', 'd']] as const) {
    const html = panel({ stage, bindingId, pathLabel: '上一步 → 下一步' }, draft)
    assert.match(html, /上一步 → 下一步.*输入映射.*执行设置.*处理方式/s)
    assert.doesNotMatch(html, /前置|后置|作为工具调用/)
  }
  const settings = panel({ stage: 'pre', bindingId: 'a' }, draft)
  assert.match(settings, /执行设置.*允许用户在对话中手动调用/s)
  assert.doesNotMatch(settings, /默认处理方式|允许用户切换处理方式|手动菜单|添加共享调用|添加工作流工具|角色工作流/)
  draft.workflows!.manual!.push({ ...step('manual-link'), source_binding_id: 'a', mode: 'direct', allow_switch: true })
  const open = panel({ stage: 'pre', bindingId: 'a' }, draft)
  assert.match(open, /允许用户在对话中手动调用.*默认处理方式.*直接返回结果.*允许用户切换处理方式.*手动调用参数/s)
  assert.doesNotMatch(panel({ stage: 'pre', bindingId: 'b' }, draft), /默认处理方式/)
})

test('待连接工作流可独立查看参数和移除，同一片段内可映射之前的输出', () => {
  const draft = fixture()
  const binding = { ...step('check'), inputs: {
    test: { source: 'argument' as const, required: true, description: '只提供订单号' },
    info: { source: 'step' as const, step_id: '查询', field: 'payload' },
  } }
  draft.pending_workflows = [{ from: 'role:root', workflows: [step('查询'), binding] }]
  const edit = { pending: true, stage: 'handoff' as const, bindingId: 'check' }
  const html = panel(edit, draft, false, [{ ...spec, inputs: [{ name: 'test', type: 'string' }, { name: 'info', type: 'object' }] }])
  assert.match(html, /工作流 · 待连接.*移除工作流节点.*上游必填.*只提供订单号.*查询.*payload/s)
  assert.doesNotMatch(html, /插入位置|前置|后置|移除后，这条连线将恢复为按需委派/)
  assert.match(panel(edit), /此位置已不可用/)
})

test('过期位置、引用角色和跨作用域编辑不可写，工作流下架后仍能移除节点', () => {
  const draft = fixture()
  draft.roles[0].app_id = 'other'
  for (const edit of [
    { stage: 'pre', index: 4 }, { stage: 'pre', roleId: 'missing' }, { stage: 'pre', roleId: 'worker' },
    { stage: 'pre', roleId: 'root', bindingId: 'a' }, { stage: 'manual', roleId: 'root' },
  ] as NodeEdit[]) {
    assert.doesNotMatch(panel(edit, draft), /应用节点|移除工作流节点/)
  }
  const gone = panel({ stage: 'pre', bindingId: 'a' }, draft, false, [])
  assert.match(gone, /移除工作流节点.*该工作流已不可用/s)
  assert.doesNotMatch(gone, /应用节点/)
})

test('在连线上添加的工作流直接显示上下游角色、校验条件、上游输出和同线节点', () => {
  const draft = fixture()
  const target = { stage: 'handoff', from: 'root', roleId: 'worker' } as const
  const first = { ...step('格式校验'), mode: 'validate', passed_field: 'passed' }
  const second = { ...step('内容校验'), mode: 'validate', passed_field: 'passed', inputs: {
    test: { source: 'argument' as const, required: true, description: '提取订单号' },
    detail: { source: 'step' as const, step_id: first.id, field: 'payload' },
  } }
  draft.delegations[0].workflows = [first, second]
  const definition: WorkflowSpec = { ...spec, inputs: [{ name: 'test', type: 'string' }, { name: 'detail', type: 'object' }] }
  const html = panel({ ...target, bindingId: second.id }, draft, false, [definition])
  assert.match(html, /root → worker.*所有校验通过.*位置 2 \/ 2.*校验通过后继续.*通过字段.*passed/s)
  assert.match(html, /test.*上游必填.*由上游角色提供.*提取订单号.*格式校验.*payload.*上游角色输出示例/s)
  assert.doesNotMatch(html, /固定前置|作为工具调用|调用角色|智能体按需调用/)
  draft.delegations[0].trigger = 'on_demand'
  const optional = panel({ ...target, bindingId: second.id }, draft, false, [definition])
  assert.match(optional, /按需调用.*本次委派的任务正文.*调用时必填.*调用参数示例.*委派任务正文/s)
  assert.doesNotMatch(optional, /上游角色输出后|上游角色输出示例/)
  assert.match(panel({ ...target, index: 1 }, draft), /插入位置 2 \/ 3/)
  assert.match(panel({ ...target, from: 'worker' }, draft), /此位置已不可用/)
  assert.match(panel({ ...target, bindingId: 'a' }, draft), /此位置已不可用/)
  assert.match(panel({ ...target, roleId: 'root' }, draft), /此位置已不可用/)
})
