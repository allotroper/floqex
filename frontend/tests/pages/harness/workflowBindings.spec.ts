import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { api } from '@/api/client'
import { harnessApi, type HarnessDraft, type Role, type WorkflowBinding, type WorkflowSpec } from '@/api/harness'
import {
  brokenHandoff, brokenReference, clearRoleBindings, lookup, manualChoice, manualMenu, newBinding, preceding,
  reusableSteps, sameWorkflowBindings, stepOptions, updateBindings, updateHandoff, withoutShared,
} from '@/pages/harness/workflowBindings'
import { canRunManuallyAlone, linkedManual, manualForNode, setLinkedManual, setManualOnly } from '@/pages/harness/manualAccess'
import { submissionSignature } from '@/pages/harness/runStream'

const spec: WorkflowSpec = {
  app_id: '9111999900008888777', version_id: '1234', current: true, name: '检查',
  inputs: [
    { name: 'flag', type: 'bool', required: true }, { name: 'count', type: 'int' },
    { name: 'memo', type: 'string', has_default: true }, { name: 'items', type: 'array' },
    { name: 'detail', type: 'object' }, { name: 'hidden', type: 'string' },
  ],
  outputs: [{ name: 'passed', type: 'bool' }, { name: 'size', type: 'int' }, { name: 'result', type: 'object' }],
}
function role(id: string): Role {
  return { id, name: id, prompt: '', required: true, provider_id: '1', model_id: '2' }
}
function draft(): HarnessDraft {
  return {
    revision: 3, root_role: role('root'), roles: [role('role_1')], delegations: [{ from: 'root', to: 'role_1' }],
    failure_policy: 'required', limits: { max_children: 4, max_depth: 3, max_steps: 32 }, layout: {},
  }
}
function step(id: string): WorkflowBinding {
  return { ...newBinding('pre', spec), id }
}

test('保存回读需保留待连接的工作流、端点、顺序和参数约束', () => {
  const data = draft()
  const first = newBinding('handoff', spec)
  first.inputs!.flag.required = true
  const chain = { from: 'role:root', workflows: [first, newBinding('handoff', spec)] }
  data.pending_workflows = [chain]
  assert.ok(sameWorkflowBindings(data, structuredClone(data)))
  assert.ok(sameWorkflowBindings(data, { ...data, end_detached: false }))
  assert.ok(!sameWorkflowBindings(data, { ...data, end_detached: true }))
  assert.ok(!sameWorkflowBindings(data, draft()))
  assert.ok(!sameWorkflowBindings(data, { ...data, pending_workflows: [{ ...chain, from: 'start' }] }))
  assert.ok(!sameWorkflowBindings(data, { ...data, pending_workflows: [{ ...chain, workflows: [...chain.workflows].reverse() }] }))
  for (const settings of [{ trigger: 'on_demand' as const }, { description: '先查知识库' }]) {
    assert.ok(!sameWorkflowBindings(data, { ...data, pending_workflows: [{ ...chain, ...settings }] }))
    assert.ok(!sameWorkflowBindings(data, { ...data, delegations: [{ ...data.delegations[0], ...settings }] }))
  }
  const changed = structuredClone(data)
  delete changed.pending_workflows![0].workflows[0].inputs!.flag.required
  assert.ok(!sameWorkflowBindings(data, changed))
  assert.ok(sameWorkflowBindings({ ...data, pending_workflows: [] }, draft()))
})

test('新工作流默认跟随最新发布版本，旧配置和显式固定只解析指定版本', () => {
  const old = { ...spec, current: false }
  const current = { ...spec, version_id: '2345' }
  const other = { ...spec, app_id: 'other' }
  for (const stage of ['pre', 'post', 'handoff', 'manual', 'tools'] as const) {
    const row = newBinding(stage, spec)
    assert.equal(row.follow_latest, true)
    assert.ok(!('version_id' in row))
    assert.equal(lookup([spec], row), spec)
    assert.equal(lookup([old, other, current], row), current)
    assert.equal(lookup([old, other], row), undefined)
    const fixed = { ...row, follow_latest: false, version_id: spec.version_id }
    assert.equal(lookup([current, old], fixed), old)
    assert.equal(lookup([current], fixed), undefined)
    assert.equal(lookup([current, old], { ...fixed, follow_latest: undefined }), old)
  }
  const binding = newBinding('manual', spec)
  assert.equal(!!binding.optional || !!binding.allow_switch, false)
  assert.equal(binding.reuse_from, undefined)
  assert.equal(binding.mode, 'agent')
})

test('复制共享工具、关联手动入口和保存回读均保留来源版本策略，只复用同策略同版本结果', () => {
  const current = newBinding('tools', spec)
  const fixed = { ...current, follow_latest: false, version_id: spec.version_id }
  for (const source of [current, fixed]) {
    const shared = { ...source, role_ids: ['root'] }
    const copy = newBinding('tools', spec, shared)
    const menu = manualForNode(source, spec)
    for (const row of [copy, menu]) {
      assert.equal(row.follow_latest, source.follow_latest)
      assert.equal(row.version_id, source.version_id)
    }
    const data = draft()
    const prior = { ...step('prior'), version_id: source.version_id, follow_latest: source.follow_latest }
    const other = { ...step('other'), version_id: source.follow_latest ? spec.version_id : '4321', follow_latest: false }
    data.workflows = { pre: [prior, other], tools: [shared], manual: [{ ...menu, reuse_from: prior.id }] }
    assert.deepEqual(reusableSteps(data, menu), [prior])
    assert.equal(brokenReference(data), '')
    const saved: HarnessDraft = JSON.parse(JSON.stringify(data))
    if (!source.follow_latest) delete saved.workflows!.tools![0].follow_latest
    assert.ok(sameWorkflowBindings(data, saved))
    saved.workflows!.manual![0].follow_latest = !source.follow_latest
    saved.workflows!.manual![0].version_id = source.follow_latest ? spec.version_id : undefined
    assert.ok(!sameWorkflowBindings(data, saved))
    assert.ok(brokenReference(saved))
  }
})

test('独立工具保留原参数并撤销共享成员，删除、引用和重用角色 ID 不恢复权限', () => {
  const d = draft()
  const shared = { ...newBinding('tools', spec), role_ids: ['root', 'role_1'] }
  d.workflows = { tools: [shared] }
  const child = d.roles[0]
  const copy = newBinding('tools', spec, shared)
  assert.equal(newBinding('pre', spec, shared).mode, 'context')
  assert.equal(newBinding('post', spec, shared).mode, 'replace')
  assert.notEqual(copy.id, shared.id)
  assert.deepEqual(copy.inputs, shared.inputs)
  assert.equal(copy.role_ids, undefined)
  const bound = updateBindings(d, child, 'tools', [copy])
  assert.deepEqual(bound.workflows?.tools?.[0].role_ids, ['root'])
  assert.deepEqual(bound.roles[0].workflows?.tools, [copy])
  assert.deepEqual(shared.role_ids, ['root', 'role_1'])
  const removed = updateBindings(bound, bound.roles[0], 'tools', [])
  assert.deepEqual(removed.roles[0].workflows?.tools, [])
  assert.deepEqual(removed.workflows?.tools?.[0].role_ids, ['root'])
  assert.deepEqual(withoutShared(removed.workflows, 'root')?.tools, [])
  assert.deepEqual(clearRoleBindings(bound.roles[0], bound.workflows), { workflows: { pre: [], post: [], tools: [] } })
  assert.deepEqual(withoutShared(d.workflows, child.id)?.tools?.[0].role_ids, ['root'])
})

test('角色间工作流沿连线保存，按字段输出，回读可发现顺序、映射和校验条件丢失', () => {
  const d = draft()
  const a = newBinding('handoff', spec)
  assert.equal(a.mode, 'validate')
  assert.equal(a.passed_field, 'passed')
  assert.equal(a.optional, undefined)
  assert.deepEqual(a.inputs!.flag, { source: 'argument' })
  assert.equal(a.inputs!.text, undefined)
  a.inputs!.memo = { source: 'argument', required: true, description: '提取订单号' }
  const b = newBinding('handoff', spec)
  b.inputs!.flag = { source: 'step', step_id: a.id, field: 'passed' }
  const next = updateHandoff(d, d.delegations[0], [a, b])
  assert.deepEqual(d, draft())
  assert.equal(next.roles[0].workflows, undefined)
  assert.equal(next.root_role.workflows, undefined)
  assert.equal(brokenReference(next), '')
  assert.equal(sameWorkflowBindings(next, structuredClone(next)), true)
  for (const change of [
    (rows: WorkflowBinding[]) => rows.reverse(),
    (rows: WorkflowBinding[]) => { delete rows[0].passed_field },
    (rows: WorkflowBinding[]) => { delete rows[0].inputs!.memo.description },
    (rows: WorkflowBinding[]) => { delete rows[0].inputs!.memo.required },
    (rows: WorkflowBinding[]) => { rows[1].inputs!.flag = { source: 'argument' } },
    (rows: WorkflowBinding[]) => rows.pop(),
  ]) {
    const saved = structuredClone(next)
    change(saved.delegations[0].workflows!)
    assert.equal(sameWorkflowBindings(next, saved), false)
  }
  assert.equal(sameWorkflowBindings(next, d), false)
  const clear = updateHandoff(next, d.delegations[0], [])
  assert.deepEqual(clear.delegations[0].workflows, [])
  assert.equal(sameWorkflowBindings(d, clear), true)
})

test('每条连线的前序结果独立，禁止跨线及逆序引用，单纯改动其他父角色无影响', () => {
  const d = draft()
  const a = newBinding('handoff', { ...spec, outputs: [] })
  const b = newBinding('handoff', { ...spec, outputs: [{ name: 'approved', type: 'bool' }] })
  assert.equal(a.mode, 'replace')
  assert.equal(b.mode, 'validate')
  assert.equal(b.passed_field, undefined)
  b.inputs!.memo = { source: 'step', step_id: a.id }
  d.delegations[0].workflows = [a]
  d.roles.push(role('second'))
  d.delegations.push({ from: 'root', to: 'second' }, { from: 'second', to: 'role_1', workflows: [b] })
  assert.match(brokenReference(d), /前序节点/)
  assert.match(brokenHandoff([b, a]), /前序节点/)
  const updated = updateHandoff(d, d.delegations[2], [])
  assert.deepEqual(updated.delegations[0].workflows, [a])
  assert.equal(brokenReference(updated), '')
  assert.equal(brokenHandoff([a, b]), '')
  const branched = updateHandoff(updated, d.delegations[1], [newBinding('handoff', spec)])
  assert.equal(sameWorkflowBindings(branched, { ...branched, delegations: [...branched.delegations].reverse() }), false)
})

test('串行映射只能引用当前任务已完成的步骤，重排、删除及改版后检测失效引用', () => {
  const d = draft()
  const first = step('first')
  const second: WorkflowBinding = { ...step('second'), inputs: { flag: { source: 'step', step_id: first.id, field: 'passed' } } }
  d.workflows = { pre: [first, second], manual: [{ ...newBinding('manual', spec), reuse_from: first.id }] }
  d.root_role.workflows = { pre: [step('local')], post: [{ ...step('result'), mode: 'keep' }] }
  d.roles[0].workflows = { pre: [step('child')] }
  const ids = (list: WorkflowBinding[]) => list.map(b => b.id)
  assert.deepEqual(ids(preceding(d, undefined, 'pre', second.id)), ['first'])
  assert.deepEqual(ids(preceding(d, undefined, 'post', 'last')), ['first', 'second', 'local', 'result'])
  assert.deepEqual(ids(preceding(d, d.root_role, 'tools', 'tool')), ['first', 'second', 'local'])
  assert.deepEqual(ids(preceding(d, d.roles[0], 'post', 'tool')), ['child'])
  assert.deepEqual(preceding(d, undefined, 'tools', 'shared'), [])
  assert.deepEqual(ids(reusableSteps(d, first)), ['first', 'second', 'local'])
  assert.deepEqual(reusableSteps(d, { ...first, version_id: spec.version_id, follow_latest: false }), [])
  const outputs = (type: 'object' | 'string' | 'float') =>
    stepOptions([first], [spec], { name: 'param', type }).map(option => option.input)
  assert.deepEqual(outputs('object'), [{ source: 'step', step_id: 'first', field: 'result' }])
  assert.deepEqual(outputs('string'), [{ source: 'step', step_id: 'first', field: undefined }])
  assert.equal(outputs('float')[0].field, 'size')
  assert.equal(brokenReference(d), '')
  for (const list of [[second, first], [second], [{ ...first, follow_latest: false, version_id: 'other' }]]) {
    assert.ok(brokenReference(updateBindings(d, undefined, 'pre', list)))
  }
})

test('回读忽略对象键和名单顺序，识别前后置顺序、版本、映射、角色或手动配置丢失', () => {
  const d = draft()
  const a = step('a')
  const b = step('b')
  d.workflows = { pre: [a, b], tools: [{ ...newBinding('tools', spec), role_ids: ['root', 'role_1'] }],
    manual: [{ ...newBinding('manual', spec), allow_switch: true, reuse_from: a.id }] }
  d.roles[0].workflows = { post: [{ ...step('p'), mode: 'keep', optional: false,
    inputs: { detail: { source: 'constant', value: { flag: false, size: 0, memo: '' } } } }] }
  const saved = structuredClone(d)
  saved.workflows!.tools![0].role_ids!.reverse()
  const post = saved.roles[0].workflows!.post![0]
  delete post.optional
  post.inputs!.detail.value = { memo: '', size: 0, flag: false }
  assert.ok(sameWorkflowBindings(d, saved))
  assert.ok(sameWorkflowBindings(draft(), { ...draft(), workflows: { pre: [] } }))
  for (const alter of [
    (row: HarnessDraft) => row.workflows!.pre!.reverse(),
    (row: HarnessDraft) => { row.workflows!.pre![0].version_id = '5' },
    (row: HarnessDraft) => { delete row.workflows!.manual![0].allow_switch },
    (row: HarnessDraft) => { delete row.workflows!.manual![0].reuse_from },
    (row: HarnessDraft) => { row.workflows!.tools![0].role_ids!.pop() },
    (row: HarnessDraft) => { delete row.roles[0].workflows },
    (row: HarnessDraft) => { row.roles[0].workflows!.post![0].inputs!.detail.value = { memo: '', size: 0 } },
  ]) {
    const changed = structuredClone(saved)
    alter(changed)
    assert.equal(sameWorkflowBindings(d, changed), false)
  }
})

test('调试仅开放手动参数，锁定默认方式并保留空文本、零、false 和结构化值', () => {
  const binding = newBinding('manual', spec)
  binding.inputs!.hidden = { source: 'constant', value: '固定参数' }
  const set = { manual: [binding], pre: [step('fixed')], tools: [newBinding('tools', spec)] }
  assert.deepEqual(manualMenu(set, []), [])
  const menu = manualMenu(set, [spec])
  assert.equal(menu.length, 1)
  const item = menu[0]
  assert.deepEqual(item.inputs?.map(f => f.name), ['flag', 'count', 'memo', 'items', 'detail'])
  const raw = new Map([['flag', 'false'], ['count', '0'], ['memo', ''], ['items', '[false,1,null]'], ['detail', '{"key":"值"}'],
    ['hidden', '尝试覆盖'], ['conversation_id', '私有']])
  const choice = manualChoice(item, 'direct', raw)
  assert.deepEqual(choice, { binding_id: binding.id, mode: 'agent',
    inputs: { flag: false, count: 0, memo: '', items: [false, 1, null], detail: { key: '值' } } })
  assert.equal(manualChoice({ ...item, allow_switch: true }, 'direct', raw).mode, 'direct')
  assert.throws(() => manualChoice(item, 'agent', new Map()), /flag/)
  for (const [name, value] of [['flag', '0'], ['count', '1.5'], ['detail', '[]'], ['items', '[1e400]']]) {
    assert.throws(() => manualChoice(item, 'agent', new Map(raw).set(name, value)), new RegExp(name))
  }
})

test('广场和草稿目录独立，普通请求省略工作流，重试区分绑定、方式和内容', async t => {
  const client = harnessApi('space', 'app')
  const signal = new AbortController().signal
  const get = t.mock.method(api, 'get', async () => ({}))
  await client.workflows(signal)
  await client.manualWorkflows(signal)
  assert.deepEqual(get.mock.calls.map(call => call.arguments[0]), [
    '/v1/workspace/space/apps/app/harness/workflows', '/v1/plaza/workspace/space/apps/app/workflows',
  ])
  const post = t.mock.method(api, 'post', async () => ({}))
  const choice = { binding_id: 'binding', mode: 'direct' as const, inputs: { key: { x: false, y: 0 } } }
  await client.debug('q', 'r1', 3, undefined, choice)
  await client.submit('q', 'r2', 'c', undefined, { skip_personal_skills: true }, choice)
  await client.submit('q', 'r3')
  assert.deepEqual(post.mock.calls.map(call => JSON.parse(JSON.stringify(call.arguments[1]))), [
    { query: 'q', request_id: 'r1', draft_revision: 3, workflow: choice },
    { query: 'q', request_id: 'r2', conversation_id: 'c', skip_personal_skills: true, workflow: choice },
    { query: 'q', request_id: 'r3' },
  ])
  const signature = (workflow?: Parameters<typeof submissionSignature>[5]) =>
    submissionSignature('q', 3, 'c', undefined, undefined, workflow)
  assert.equal(signature(choice), signature({ ...choice, inputs: { key: { y: 0, x: false } } }))
  assert.notEqual(signature(choice), signature())
  assert.notEqual(signature(choice), signature({ ...choice, mode: 'agent' }))
  assert.notEqual(signature(choice), signature({ ...choice, binding_id: 'another' }))
  assert.notEqual(signature(choice), signature({ ...choice, inputs: { key: { x: true, y: 0 } } }))
})

test('手动调用按节点独立开关，参数、公开说明、版本和旧授权互不串用', () => {
  const data = draft()
  const source = { ...newBinding('tools', spec), version_id: spec.version_id, follow_latest: false,
    description: '仅限角色的调用提示', role_ids: ['role_1'] }
  source.inputs!.flag = { source: 'constant', value: false }
  source.inputs!.memo = { source: 'argument', required: true, description: '内部说明' }
  const legacy = { ...newBinding('manual', spec), mode: 'direct' }
  data.workflows = { tools: [source], manual: [legacy] }
  assert.equal(linkedManual(data, source.id), undefined)
  const menu = manualForNode(source, spec)
  assert.equal(menu.source_binding_id, source.id)
  assert.notEqual(menu.id, source.id)
  assert.equal(menu.role_ids, undefined)
  assert.equal(menu.description, spec.description)
  assert.equal(menu.mode, 'agent')
  assert.equal(!!menu.allow_switch, false)
  assert.deepEqual(menu.inputs!.flag, { source: 'argument' })
  assert.deepEqual(menu.inputs!.memo, { source: 'argument' })
  const open = setLinkedManual(data, source.id, menu)
  assert.equal(linkedManual(open, source.id), menu)
  assert.equal(manualMenu(open.workflows, [spec]).length, 2)
  const edited = { ...menu, allow_switch: true, mode: 'direct', reuse_from: 'earlier' }
  const newer = manualForNode({ ...source, version_id: undefined, follow_latest: true }, spec, edited)
  assert.equal(newer.id, menu.id)
  assert.equal(newer.reuse_from, undefined)
  assert.equal(newer.follow_latest, true)
  assert.equal(newer.version_id, undefined)
  const changed = setLinkedManual(open, source.id, edited)
  assert.deepEqual(changed.workflows?.manual, [legacy, edited])
  assert.equal(sameWorkflowBindings(changed, setLinkedManual(changed, source.id, { ...edited, source_binding_id: undefined })), false)
  assert.deepEqual(setLinkedManual(changed, source.id), data)
  assert.deepEqual(data.workflows.manual, [legacy])
  assert.deepEqual(setLinkedManual({ ...data, workflows: { manual: [menu] } }, source.id).workflows?.manual, [])
})

test('仅手动调用的独立节点保留坐标和原标识，半成品分支和校验节点不会被转换', () => {
  const data = draft()
  const row = { ...step('single'), mode: 'replace' }
  const chain = { workflows: [row] }
  data.pending_workflows = [chain]
  data.layout = { 'binding:single': { x: 24, y: 80 } }
  assert.ok(canRunManuallyAlone(chain, row))
  assert.ok(!canRunManuallyAlone({ ...chain, to: 'end' }, row))
  assert.ok(!canRunManuallyAlone({ ...chain, from: 'role:root' }, row))
  assert.ok(!canRunManuallyAlone({ ...chain, workflows: [row, step('x')] }, row))
  assert.ok(!canRunManuallyAlone(chain, { ...row, mode: 'validate' }))
  assert.ok(!canRunManuallyAlone(chain, { ...row, inputs: { text: { source: 'argument', required: true } } }))
  const manual = { ...row, mode: 'direct', allow_switch: true }
  const open = setManualOnly(data, manual, true)
  assert.deepEqual(open.pending_workflows, [])
  assert.deepEqual(open.workflows?.manual, [manual])
  assert.deepEqual(open.layout, data.layout)
  const closed = setManualOnly(open, manual, false)
  assert.equal(closed.pending_workflows?.[0].workflows[0].id, row.id)
  assert.equal(closed.pending_workflows?.[0].workflows[0].mode, 'replace')
  assert.equal(closed.pending_workflows?.[0].workflows[0].allow_switch, undefined)
  assert.deepEqual(closed.workflows?.manual, [])
  assert.deepEqual(closed.layout, data.layout)
})
