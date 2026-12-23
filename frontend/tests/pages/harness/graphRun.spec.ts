import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import type { HarnessRun, HarnessStep } from '@/api/harness'
import { delegationRan, graphRun, type RunTarget } from '@/pages/harness/graphRun'
import NodeRunDetails from '@/pages/harness/NodeRunDetails'

function run(...steps: HarnessStep[]): HarnessRun {
  return {
    run_id: 'run', origin: 'debug', conversation_id: '', version_id: 'draft-2',
    query: 'private question', answer: 'private draft', error_code: '',
    status: 'running', revision: 3, last_seq: 3, steps,
  }
}

function turn(position: number, role = 'root', task = 'root', parent = ''): HarnessStep {
  return {
    position, node_id: role, role_name: '同名角色', task_id: task, parent_id: parent,
    status: 'succeeded', kind: 'agent.turn', text: 'private text', thinking: 'private thinking',
    argument_keys: ['private key'], assignment: 'private assignment',
  }
}

function workflow(step: HarnessStep, phase: NonNullable<HarnessStep['workflow']>['phase'], id = 'check'): HarnessStep {
  return { ...step, kind: 'workflow', node_role_id: step.node_role_id ?? step.node_id, node_id: 'review_' + id,
    workflow: { name: '审查', phase, binding_id: id, version_id: '901', duration_ms: 0 } }
}

function render(data: HarnessRun, target: RunTarget) {
  return renderToStaticMarkup(createElement(NodeRunDetails, { run: data, target, name: '审查', close() {} }))
}

test('自定义节点 ID 不改变调试画布的角色、引用、委派和工作流匹配', () => {
  const main = { ...turn(0, 'coordinator'), node_role_id: 'root' }
  const child = { ...turn(1, 'editor', 'child', 'root'), node_role_id: 'role_1' }
  const nested = { ...turn(2, 'editor.helper', 'inner', 'child'), node_role_id: 'role_1.role_2' }
  const tool = workflow({ ...child, position: 3 }, 'tool')
  const data = run(main, child, nested, tool)
  assert.equal(delegationRan(data, 'root', 'role_1'), true)
  assert.equal(delegationRan(data, 'coordinator', 'editor'), false)
  assert.deepEqual(graphRun(data, { kind: 'role', roleId: 'role_1', from: 'root' }).steps, [child])
  assert.deepEqual(graphRun(data, { kind: 'role', roleId: 'role_1', reference: true }).steps, [child, nested, tool])
  const target: RunTarget = { kind: 'workflow', stage: 'tools', bindingId: 'check', roleIds: ['role_1'] }
  assert.deepEqual(graphRun(data, target).steps, [tool])
  assert.deepEqual(graphRun(data, { ...target, bindingId: tool.node_id }).steps, [])
  assert.match(render(data, target), /review_check/)
})

test('节点用绑定、所属范围和阶段定位，手动直出不点亮主模型', () => {
  const data = run(workflow(turn(0), 'harness_pre'), workflow(turn(1), 'role_pre'),
    workflow(turn(2), 'manual'), workflow(turn(3), 'role_post'), workflow(turn(4), 'harness_post'))
  const global: RunTarget = { kind: 'workflow', bindingId: 'check', stage: 'pre' }
  const positions = (patch: Partial<RunTarget>) => graphRun(data, { ...global, ...patch }).steps.map(s => s.position)
  assert.deepEqual(positions({}), [0])
  assert.deepEqual(positions({ roleId: 'root' }), [1])
  assert.deepEqual(positions({ stage: 'manual' }), [2])
  assert.deepEqual(positions({ stage: 'post', roleId: 'root' }), [3])
  assert.deepEqual(positions({ stage: 'post' }), [4])
  assert.deepEqual(positions({ bindingId: 'other' }), [])
  assert.equal(graphRun(data, { kind: 'role', roleId: 'root' }).status, 'idle')
  assert.equal(graphRun(data, { kind: 'start' }).status, 'succeeded')
  assert.equal(graphRun(data, { kind: 'end' }).status, 'idle')
  assert.equal(graphRun({ ...data, status: 'succeeded' }, { kind: 'end' }).status, 'succeeded')
})

test('手动调用记录归到来源卡，不冒充原分支执行，忽略其他入口和子任务中的同名调用', () => {
  const target: RunTarget = {
    kind: 'workflow', bindingId: 'check', manualBindingId: 'chat', stage: 'handoff', roleId: 'law', from: 'root',
  }
  const data = run(workflow(turn(1), 'manual', 'chat'), workflow(turn(0), 'manual', 'other'),
    workflow(turn(2, 'law', 'A', 'root'), 'manual', 'chat'))
  assert.deepEqual(graphRun(data, target).steps.map(s => s.position), [1])
  assert.equal(graphRun(data, target, 'connection').status, 'idle')
  assert.match(render(data, target), /第 2 步 · 手动调用/)
  data.steps.push(turn(3), workflow(turn(4, 'law', 'A', 'root'), 'handoff'))
  assert.deepEqual(graphRun(data, target).steps.map(s => s.position), [1, 4])
  assert.deepEqual(graphRun(data, target, 'connection').steps.map(s => s.position), [4])
  assert.match(render(data, target), /第 5 步 · 角色间工作流/)
})

test('多次委派按任务关系匹配，折叠的引用只包含自己和所属团队', () => {
  const data = run(turn(0), turn(1, 'law', 'A', 'root'), turn(2, 'law', 'B', 'root'),
    turn(3, 'law.audit', 'C', 'B'), turn(4, 'lawyer', 'D', 'root'),
    workflow(turn(5, 'law', 'A', 'root'), 'role_post'))
  assert.ok(delegationRan(data, 'root', 'law'))
  assert.ok(delegationRan(data, 'law', 'law.audit'))
  assert.ok(!delegationRan(data, 'root', 'law.audit'))
  assert.ok(!delegationRan(data, 'law', 'lawyer'))
  const target: RunTarget = { kind: 'role', roleId: 'law' }
  assert.deepEqual(graphRun(data, target).steps.map(s => s.position), [1, 2])
  assert.deepEqual(graphRun(data, { ...target, reference: true }).steps.map(s => s.position), [1, 2, 3, 5])
  const html = render(data, target)
  assert.match(html, /子任务 1/)
  assert.match(html, /子任务 2/)
  assert.doesNotMatch(html, /private/)
})

test('共享工具区分调用者和重复调用，活跃节点优先，重连不覆盖失败', () => {
  const a = workflow(turn(0, 'law', 'A', 'root'), 'tool')
  const b = workflow(turn(1, 'law', 'B', 'root'), 'tool')
  const c = workflow(turn(2, 'finance', 'C', 'root'), 'tool')
  const other = workflow(turn(3, 'reference', 'D', 'root'), 'tool')
  const data = run({ ...c, status: 'failed' }, { ...b, status: 'running' }, a, other)
  const target: RunTarget = { kind: 'workflow', bindingId: 'check', stage: 'tools', roleIds: ['law', 'finance'] }
  assert.deepEqual(graphRun(data, target).steps.map(s => s.position), [0, 1, 2])
  assert.deepEqual(data.steps.map(s => s.position), [2, 1, 0, 3])
  assert.equal(graphRun(data, target).status, 'running')
  assert.equal(graphRun({ ...data, status: 'paused' }, target).status, 'paused')
  assert.equal(graphRun(data, { ...target, roleId: 'finance' }).status, 'failed')
  assert.match(render(data, { ...target, roleId: 'finance' }), /子任务 3/)
  assert.equal(graphRun(data, { ...target, roleId: 'reference' }).status, 'idle')
  data.steps[1].status = 'succeeded'
  assert.equal(graphRun(data, target).status, 'failed')
  data.steps[1].status = 'needs_reconciliation'
  assert.equal(graphRun(data, target).status, 'needs_reconciliation')
  data.steps[1].status = 'waiting_approval'
  assert.equal(graphRun(data, target).status, 'waiting_approval')
})

test('角色间校验绑定实际父任务，拒绝时不点亮下游角色和其他连线', () => {
  const denied = workflow(turn(2, 'law', 'A', 'root'), 'handoff', 'second')
  denied.workflow!.rejected = true
  const data = run(turn(0), workflow(turn(1, 'law', 'A', 'root'), 'handoff', 'first'), denied)
  const target: RunTarget = { kind: 'workflow', stage: 'handoff', bindingId: 'second', roleId: 'law', from: 'root' }
  assert.equal(graphRun(data, { ...target, bindingId: 'first' }).status, 'succeeded')
  assert.equal(graphRun(data, target).status, 'failed')
  assert.equal(graphRun(data, { kind: 'role', roleId: 'law', reference: true }).status, 'idle')
  assert.equal(delegationRan(data, 'root', 'law'), false)
  assert.match(render(data, target), /角色间工作流.*校验未通过/s)
  data.steps.push(turn(3, 'finance', 'B', 'root'), turn(4, 'law', 'C', 'B'))
  assert.equal(graphRun(data, { ...target, from: 'finance' }).status, 'idle')
  assert.equal(graphRun(data, { kind: 'role', roleId: 'law', from: 'root' }).status, 'idle')
  assert.equal(graphRun(data, { kind: 'role', roleId: 'law', from: 'finance' }).status, 'succeeded')
})

test('审核拒绝覆盖图成功，节点详情只展示公开元数据并保留零毫秒', () => {
  const step = workflow(turn(0), 'harness_post')
  step.workflow!.rejected = true
  const data = run(step)
  data.previews_hidden = true
  data.status = 'failed'
  data.workflow_reason = 'private untrusted value'
  const target: RunTarget = { kind: 'workflow', stage: 'post', bindingId: 'check' }
  assert.equal(graphRun(data, target).status, 'failed')
  assert.equal(graphRun(data, { kind: 'end' }).status, 'failed')
  const html = render(data, target)
  assert.match(html, /审核未通过/)
  assert.match(html, /版本 901/)
  assert.match(html, /0 毫秒/)
  assert.doesNotMatch(html + render(data, { kind: 'end' }) + render(data, { kind: 'start' }), /private/)
  const manual = workflow(turn(1), 'manual')
  manual.workflow!.reused = true
  assert.match(render(run(manual), { ...target, stage: 'manual' }), /已复用上游结果/)
  const rejected = workflow(turn(1, 'law', 'A', 'root'), 'role_post')
  rejected.workflow!.rejected = true
  const pending = workflow(turn(2, 'law', 'B', 'root'), 'role_post')
  pending.status = 'running'
  assert.equal(graphRun(run(rejected, pending), { ...target, roleId: 'law' }).status, 'failed')
})
