import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { NodeStage, WorkflowBinding, WorkflowSpec, WorkflowStage } from '@/api/harness'
import WorkflowInputMapping, { ArgumentExample } from '@/pages/harness/WorkflowInputMapping'
import { workflowParameters, type ConstantDraft } from '@/pages/harness/workflowInputPlan'
import { newBinding } from '@/pages/harness/workflowBindings'

const spec: WorkflowSpec = {
  name: '合同检查', app_id: 'contract', version_id: '2133500976886190080', current: true,
  inputs: [
    { name: 'amount', type: 'float', required: true }, { name: 'flag', type: 'bool', required: true },
    { name: 'memo', type: 'string', has_default: true }, { name: 'company', type: 'string' },
    { name: 'items', type: 'array' }, { name: 'detail', type: 'object' }, { name: 'total', type: 'int' },
  ],
  outputs: [{ name: 'sum', type: 'int' }, { name: 'passed', type: 'bool' }, { name: 'line', type: 'string' }],
}
const earlier = { ...newBinding('pre', spec), id: 'extract' }
function build(inputs: WorkflowBinding['inputs'], stage: WorkflowStage = 'pre', constants = new Map<string, string>()) {
  const pending = new Map<string, ConstantDraft>()
  for (const field of spec.inputs ?? []) {
    if (constants.has(field.name)) pending.set(field.name, { type: field.type, raw: constants.get(field.name) })
  }
  return workflowParameters(spec, { ...newBinding(stage, spec), inputs }, stage, [earlier], [spec], pending)
}
function render(plan: ReturnType<typeof build>, stage: NodeStage = 'pre', submitted = false) {
  return renderToStaticMarkup(<>
    <WorkflowInputMapping plan={plan} stage={stage}
      submitted={submitted} map={() => assert.fail()} changeConstant={() => assert.fail()} />
    {(stage === 'tools' || stage === 'handoff') && <ArgumentExample rows={plan.rows} handoff={stage === 'handoff'} />}
  </>)
}

test('仅需正文的版本不显示空的自定义参数分区', () => {
  const plain = { ...spec, inputs: [] }
  const plan = workflowParameters(plain, newBinding('pre', plain), 'pre', [], [plain], new Map())
  assert.deepEqual(plan.inputs, {})
  assert.equal(plan.rows[0].source, 'current')
  const html = render(plan)
  assert.match(html, /任务正文.*text.*内置.*当前正文/s)
  assert.doesNotMatch(html, /conversation_id|个必填项|自定义参数/)
})

test('按类型和阶段列出来源，缺失必填项阻止提交，默认值与选填省略不写入请求', () => {
  const plan = build({})
  assert.deepEqual(plan.issues.map(row => row.field.name), ['amount', 'flag'])
  assert.equal(plan.inputs, undefined)
  assert.deepEqual(plan.rows[1].options.map(o => o.value), ['constant', 'step'])
  assert.deepEqual(plan.rows[3].options.map(o => o.value), ['', 'current', 'task', 'constant', 'step'])
  assert.deepEqual(plan.rows[1].steps.map(o => o.input.field), ['sum'])
  assert.ok(plan.rows.find(r => r.field.name === 'items')?.options.find(o => o.value === 'step')?.disabled)
  const html = render(plan, 'pre', true)
  assert.match(html, /已配置 0\/2 个必填项.*amount.*数值.*必填.*请选择取值来源/s)
  assert.match(html, /memo.*有默认值.*使用工作流默认值.*company.*选填.*不传入/s)
  const bound = build({
    amount: { source: 'step', step_id: earlier.id, field: 'sum' },
    flag: { source: 'constant', value: false },
  })
  assert.deepEqual(Object.keys(bound.inputs!), ['amount', 'flag'])
  assert.match(render(bound), /已配置 2\/2 个必填项.*前序步骤输出.*合同检查.*sum.*否 · false/s)
})

test('固定值保留空文本、false、零与 JSON 类型，尚未输入的常量不能被当成空文本提交', () => {
  const raw = new Map([['amount', '0.5'], ['flag', 'false'], ['total', '0'], ['memo', ''],
    ['detail', '{"approved":false}'], ['items', '[0,"A"]']])
  const inputs = Object.fromEntries([...raw].map(([name]) => [name, { source: 'constant' as const }]))
  const result = build(inputs, 'post', raw).inputs!
  assert.deepEqual(Object.fromEntries(Object.entries(result).map(([name, row]) => [name, row.value])),
    { amount: 0.5, flag: false, total: 0, memo: '', detail: { approved: false }, items: [0, 'A'] })
  assert.deepEqual(build(result, 'post').inputs, result)
  raw.delete('memo')
  const invalid = build(inputs, 'post', raw)
  assert.equal(invalid.inputs, undefined)
  assert.match(render(invalid, 'post', true), /memo.*传空文本.*请填写固定值/s)
  raw.set('memo', '备注')
  for (const [key, value] of [['detail', '[]'], ['items', '{}'], ['total', '0.1'], ['flag', '1']]) {
    const failure = build(inputs, 'post', new Map(raw).set(key, value))
    assert.equal(failure.inputs, undefined)
    assert.equal(failure.issues[0].field.name, key)
  }
})

test('版本或步骤变化后标出过期来源、类型和已移除的字段，用户修正前不生成映射', () => {
  const plan = build({
    amount: { source: 'current' }, flag: { source: 'step', step_id: 'deleted', field: 'passed' },
    company: { source: 'constant', value: 10 }, removed: { source: 'task' },
  })
  assert.deepEqual(plan.obsolete, ['removed'])
  assert.equal(plan.inputs, undefined)
  assert.ok(plan.issues.length === 3 && plan.issues.every(row => row.stale))
  assert.match(render(plan), /removed.*移除映射.*来源与当前参数不匹配.*原步骤或字段已失效.*参数类型已变更/s)
  const invalid = build({ amount: { source: 'step' }, flag: { source: 'argument' } })
  assert.equal(invalid.inputs, undefined)
  assert.equal(invalid.issues.length, 2)
})

test('手动调用与自主调用的参数提供方明确，审核和校验只能使用当前正文', () => {
  for (const stage of ['manual', 'tools'] as const) {
    const binding = newBinding(stage, spec)
    const plan = build(binding.inputs, stage)
    assert.deepEqual(plan.inputs, binding.inputs)
    assert.match(render(plan, stage), stage === 'manual' ? /由用户填写/ : /由智能体提供/)
  }
  for (const stage of ['pre', 'post'] as const) {
    const binding = { ...newBinding(stage, spec), mode: stage === 'post' ? 'review' : 'validate' }
    const plan = workflowParameters(spec, binding, stage, [], [spec], new Map())
    assert.equal(plan.rows[0].locked, true)
    assert.match(render(plan, stage), /校验和审核始终使用当前正文/)
  }
})

test('旧版本尚未提交的文本常量不能自动变成数值，切回旧版仍可继续编辑', () => {
  const binding = { ...newBinding('pre', spec), inputs: { amount: { source: 'constant' as const } } }
  const pending = new Map<string, ConstantDraft>([['amount', { type: 'string', raw: '123' }]])
  const current = workflowParameters(spec, binding, 'pre', [], [spec], pending)
  assert.equal(current.inputs, undefined)
  assert.match(current.rows[1].issue, /参数类型已变更/)
  assert.equal(current.rows[1].raw, undefined)
  const old: WorkflowSpec = { ...spec, inputs: [{ name: 'amount', type: 'string' }] }
  assert.deepEqual(workflowParameters(old, binding, 'pre', [], [old], pending).inputs?.amount,
    { source: 'constant', value: '123' })
})

test('工具按字段声明参数说明与调用必填项，示例只列出智能体负责的键和对应类型', () => {
  const plan = build({
    amount: { source: 'argument' }, flag: { source: 'argument' },
    company: { source: 'argument', required: true, description: '  提取合同甲方全称  ' },
    memo: { source: 'constant', value: '内部固定值' },
    items: { source: 'argument' }, detail: { source: 'argument' }, total: { source: 'argument' },
  }, 'tools')
  assert.deepEqual(plan.inputs?.company, { source: 'argument', required: true, description: '提取合同甲方全称' })
  const html = render(plan, 'tools')
  assert.match(html, /任务正文.*自定义参数.*调用时必填.*company 的参数说明.*提取合同甲方全称.*调用参数示例.*6 项，3 项必填/s)
  assert.match(html, /aria-expanded="false".*调用参数示例.*<div[^>]*hidden="".*<pre>/s)
  assert.equal((html.match(/type="checkbox" disabled=""/g) ?? []).length, 2)
  assert.doesNotMatch(html, /text 的参数说明|memo 的参数说明/)
  const example = html.match(/<pre><code>(.*?)<\/code><\/pre>/s)![1].replace(/&quot;/g, '"')
  assert.deepEqual(JSON.parse(example), {
    amount: 0.5, flag: false, company: '示例文本', items: ['示例'], detail: { key: '值' }, total: 3,
  })
})

test('工具正文交由模型提供时锁定必填，空说明和未勾选的必填开关不提交', () => {
  const inputs = {
    text: { source: 'argument' }, amount: { source: 'constant', value: 1 }, flag: { source: 'constant', value: false },
    company: { source: 'argument', description: '   ', required: false },
  } as const
  const plan = build(inputs, 'tools')
  assert.deepEqual(plan.inputs?.company, { source: 'argument' })
  assert.match(render(plan, 'tools'), /任务正文.*type="checkbox" disabled="" checked="".*text 的参数说明.*2 项，1 项必填/s)
  const tooLong = build({ ...inputs, company: { source: 'argument', description: '字'.repeat(513) } }, 'tools')
  assert.equal(tooLong.inputs, undefined)
  assert.match(tooLong.issues[0].issue, /512/)
  const manual = build(newBinding('manual', spec).inputs, 'manual')
  assert.doesNotMatch(render(manual, 'manual'), /调用参数示例|参数说明|调用时必填/)
  assert.match(render(build({ company: { source: 'current' } })), /整段正文会传给此参数，不会自动拆分字段/)
})

test('同一上游输出的同名字段共享必填要求，跨节点类型冲突时须修改参数来源', () => {
  const current: WorkflowSpec = { ...spec, inputs: [{ name: 'test', type: 'string' }] }
  const node = newBinding('handoff', current)
  const plan = (type: 'string' | 'int') => {
    const other: WorkflowSpec = { ...spec, app_id: 'peer', name: '订单校验', inputs: [{ name: 'test', type, required: true }] }
    return workflowParameters(current, node, 'handoff', [], [current, other], new Map(), [node, newBinding('handoff', other)])
  }
  const compatible = plan('string')
  assert.deepEqual(compatible.inputs, { test: { source: 'argument' } })
  assert.match(render(compatible, 'handoff'), /订单校验.*已要求上游提供此字段.*1 项，1 项必填/s)
  const conflict = plan('int')
  assert.equal(conflict.inputs, undefined)
  assert.match(render(conflict, 'handoff'), /订单校验.*同名参数.*整数输出/s)
  node.inputs!.test = { source: 'constant', value: 'fixed' }
  assert.deepEqual(plan('int').inputs, node.inputs)
})

test('转交本轮图片由绑定单独授权，保留同名普通参数和版本变更提示', () => {
  const target: WorkflowSpec = { ...spec, accepts_images: true, inputs: [{ name: 'files', type: 'string' }] }
  const binding = { ...newBinding('tools', target), forward_images: true }
  const plan = workflowParameters(target, binding, 'tools', [], [target], new Map())
  assert.deepEqual(plan.inputs, { files: { source: 'argument' } })
  assert.deepEqual(plan.images, { selected: true, allowed: true })
  assert.match(render(plan, 'tools'), /转交本轮图片/)
  assert.doesNotMatch(render(plan, 'tools'), /turn\.attachments/)
  assert.match(render(workflowParameters({ ...target, accepts_images: false }, binding, 'tools', [], [], new Map())), /此版本未接收图片/)
})

test('文件使用独立工作流权限，兼容旧字段，显式关闭优先', () => {
  const target = { ...spec, accepts_documents: true }
  const binding = { ...newBinding('tools', target), forward_documents: true }
  const plan = workflowParameters(target, binding, 'tools', [], [target], new Map())
  assert.deepEqual(plan.files, { selected: true, allowed: true })
  assert.equal(plan.images.selected, false)
  assert.deepEqual(workflowParameters({ ...target, accepts_files: false }, { ...binding, forward_files: false }, 'tools', [], [], new Map()).files, { selected: false, allowed: false })
  assert.match(render(plan, 'tools'), /转交本轮文件/)
  assert.match(render(workflowParameters({ ...target, accepts_documents: false }, binding, 'tools', [], [], new Map())), /此版本未接收文件/)
})
