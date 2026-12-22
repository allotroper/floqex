import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { harnessApi, type HarnessRun, type HarnessStep } from '@/api/harness'
import RunProgress from '@/pages/harness/RunProgress'
import { checkRun, followRun, InvalidRun, isActive, isWaiting } from '@/pages/harness/runStream'

const call: HarnessStep = {
  position: 1, kind: 'mcp.call', status: 'waiting_approval', role_id: 'planner', role_name: '计划员',
  task_id: 'task', parent_id: 'root', tool_name: 'create_event', effect: 'write', policy: 'confirm',
  approval_id: 'approval', approval_revision: 1, approval_status: 'pending', can_approve: true,
  argument_keys: ['date'], argument_digest: 'abc', expires_at: 1900000000,
}

function run(status: HarnessRun['status'], step = call): HarnessRun {
  return {
    run_id: 'run', origin: 'plaza', conversation_id: 'conversation', version_id: 'version',
    query: '安排会议', answer: '', error_code: '', status, revision: 2, last_seq: 3, steps: [step],
  }
}

function frame(type: string, data: unknown, run_id = 'run') {
  return 'data: ' + JSON.stringify({ type, run_id, data }) + '\n\n'
}

async function consume(body: string, status = 200) {
  const client = harnessApi('workspace', 'app')
  const seen: HarnessRun[] = []
  let signal: AbortSignal | undefined
  client.events = async (id, abort) => {
    assert.equal(id, 'run')
    signal = abort
    return new Response(body, { status, headers: { 'Content-Type': 'text/event-stream' } })
  }
  const old = Object.getOwnPropertyDescriptor(globalThis, 'window')
  Object.defineProperty(globalThis, 'window', { configurable: true, value: { setTimeout, clearTimeout } })
  try {
    await followRun(client, 'run', new AbortController().signal, next => {
      seen.push(checkRun(next, 'plaza', 'run', 'conversation'))
      return true
    })
    assert.equal(signal?.aborted, true)
    return seen
  } finally {
    if (old) Object.defineProperty(globalThis, 'window', old)
    else Reflect.deleteProperty(globalThis, 'window')
  }
}

test('等待审批和暂停保留任务，须重新读取快照才能继续', async () => {
  for (const status of ['waiting_approval', 'paused'] as const) {
    const pending = run(status)
    assert.ok(isActive(pending) && isWaiting(pending))
    const seen = await consume(frame('run.snapshot', pending) + frame('run.snapshot', run('running')))
    assert.deepEqual(seen, [pending])
  }
})

test('外部写入结果待核对时停止跟踪，保留原操作标识', async () => {
  const uncertain = run('needs_reconciliation', {
    ...call, status: 'needs_reconciliation', can_approve: false, approval_status: 'approved',
    operation_id: '2018301813663580127', duration_ms: 0,
  })
  assert.equal(isActive(uncertain), false)
  assert.equal(isWaiting(uncertain), false)
  const seen = await consume(frame('run.snapshot', uncertain) + frame('run.snapshot', run('succeeded')))
  assert.deepEqual(seen, [uncertain])
})

test('拒绝不同运行、会话或来源的快照与增量，鉴权失败时终止订阅', async () => {
  const pending = run('waiting_approval')
  for (const patch of [{ run_id: 'other' }, { conversation_id: 'other' }, { origin: 'debug' }]) {
    await assert.rejects(consume(frame('run.snapshot', { ...pending, ...patch })), InvalidRun)
  }
  await assert.rejects(consume(frame('step.delta', { position: 1, text: 'other' }, 'other')), InvalidRun)
  await assert.rejects(consume('{}', 403), InvalidRun)
})

test('无效审批授权、版本、日期、参数名和操作标识不得进入界面', () => {
  for (const patch of [
    { can_approve: 'false' }, { approval_revision: 1.5 }, { expires_at: 'tomorrow' }, { argument_keys: [{}] },
    { operation_id: 2018301 }, { duration_ms: -1 }, { approval_status: {} },
  ]) {
    const malformed = run('waiting_approval', { ...call, ...patch } as unknown as HarnessStep)
    assert.throws(() => checkRun(malformed, 'plaza'), InvalidRun)
  }
})

test('旧模型轮次接收独立增量，重连时从完整快照开始', async () => {
  const original = run('running', {
    position: 1, kind: 'agent.turn', status: 'running', role_id: 'root', role_name: '主智能体',
    task_id: 'root', parent_id: '', text: '已',
  })
  const delta = frame('step.delta', { position: 1, text: '完成' })
  assert.deepEqual(await consume(delta), [])
  const seen = await consume(frame('run.snapshot', original) + frame('step.thinking', { position: 1, text: '摘要' }) + delta)
  assert.equal(seen[0].steps[0].text, '已')
  assert.equal(seen[2].steps[0].thinking, '摘要')
  assert.equal(seen[2].steps[0].text, '已完成')
  const resumed = await consume(frame('run.snapshot', seen[2]) + frame('step.delta', { position: 1, text: '。' }))
  assert.equal(resumed[1].steps[0].text, '已完成。')
})

test('工作流进度仅接收公开快照，不拼接工作流正文或推理增量，异常字段拒绝回放', async () => {
  const workflow = { name: '内容检查', phase: 'manual' as const, version_id: '77', binding_id: 'check', reused: true, duration_ms: 0 }
  const step = { position: 1, kind: 'workflow', status: 'running', role_id: 'root', role_name: '主智能体', task_id: 'root', parent_id: '', workflow }
  const original = run('running', step)
  for (const type of ['step.delta', 'step.thinking']) {
    const seen = await consume(frame('run.snapshot', original) + frame(type, { position: 1, text: '未公开' }))
    assert.deepEqual(seen, [original])
  }
  const rejected = { ...run('failed', { ...step, status: 'failed' }), error_code: 'workflow_rejected', workflow_reason: '校验未通过' }
  assert.deepEqual(await consume(frame('run.snapshot', rejected)), [rejected])
  for (const patch of [{ phase: 'unknown' }, { reused: 'false' }, { rejected: 'false' }, { duration_ms: -1 }, { binding_id: 3 }, { version_id: {} }]) {
    const invalid = run('running', { ...step, workflow: { ...workflow, ...patch } } as unknown as HarnessStep)
    assert.throws(() => checkRun(invalid, 'plaza'), InvalidRun)
  }
  assert.throws(() => checkRun({ ...rejected, workflow_reason: {} } as HarnessRun, 'plaza'), InvalidRun)
})

test('后置工作流隐藏整个团队的候选正文、思考和委派，重连与回放仅保留成功的最终答案', async () => {
  const model = { position: 1, kind: 'agent.turn', status: 'running', role_id: 'planner', role_name: '计划员',
    task_id: 'a', parent_id: 'root', text: '候选', thinking: '过程', assignment: '草稿' }
  const pending = { ...run('running', model), previews_hidden: true, answer: '未完成' }
  const delta = frame('step.delta', { position: 1, text: '片段' })
  const [first, next] = await consume(frame('run.snapshot', pending) + delta)
  assert.equal(first.answer, '')
  assert.equal(first.steps[0].text, undefined)
  assert.equal(first.steps[0].thinking, undefined)
  assert.equal(first.steps[0].assignment, undefined)
  assert.equal(next, undefined)
  const post = { ...model, position: 2, kind: 'workflow',
    workflow: { phase: 'role_post' as const, name: '审核', binding_id: 'review', version_id: '8' } }
  for (const status of ['failed', 'succeeded'] as const) {
    const restored = { ...run(status), steps: [model, post], answer: '最终结果' }
    const [snapshot] = await consume(frame('run.snapshot', restored))
    assert.equal(snapshot.answer, status === 'succeeded' ? '最终结果' : '')
    assert.equal(snapshot.steps[0].text, undefined)
    assert.deepEqual(snapshot.steps[1].workflow, post.workflow)
  }
  assert.throws(() => checkRun({ ...pending, previews_hidden: 'false' } as unknown as HarnessRun, 'plaza'), InvalidRun)
})

test('协作记录区分工作流执行完毕和业务审核未通过，仅展示公开原因与步骤摘要', () => {
  for (const phase of ['harness_pre', 'role_pre', 'role_post', 'harness_post'] as const) {
    const step: HarnessStep = {
      position: 0, kind: 'workflow', status: 'succeeded', role_id: 'root', role_name: '主智能体',
      task_id: 'task', parent_id: '', text: '内部原文', thinking: '内部过程',
      workflow: { phase, rejected: true, name: '核对订单', binding_id: 'binding', version_id: '4008', duration_ms: 0 },
    }
    const failed = checkRun({ ...run('failed', step), error_code: 'workflow_rejected', workflow_reason: '订单号无效' }, 'plaza')
    const task = { run: failed, active: false } as Parameters<typeof RunProgress>[0]['task']
    const html = renderToStaticMarkup(createElement(RunProgress, { task }))
    assert.match(html, /订单号无效/)
    assert.match(html, /核对订单.*4008.*耗时 0 毫秒/s)
    assert.match(html, phase.endsWith('_pre') ? /hr-state">校验未通过/ : /hr-state">审核未通过/)
    assert.doesNotMatch(html, /已完成|历史步骤|内部原文|内部过程/)
  }
})

test('角色间工作流可回放，校验失败时不提前展示上游输出', async () => {
  const model = { position: 1, kind: 'agent.turn', status: 'succeeded', role_id: 'root', role_name: '主角色',
    task_id: 'root', parent_id: '', text: '未通过的上游结果', thinking: '草稿' }
  const check: HarnessStep = { position: 2, kind: 'workflow', status: 'failed', role_id: 'worker', role_name: '核对员',
    task_id: 'child', parent_id: 'root', workflow: { phase: 'handoff', name: '格式校验', version_id: '77', binding_id: 'v', rejected: true } }
  const failed = { ...run('failed'), steps: [model, check], error_code: 'workflow_rejected' }
  const [result] = await consume(frame('run.snapshot', failed))
  assert.equal(result.steps[0].text, undefined)
  assert.equal(result.steps[0].thinking, undefined)
  assert.equal(result.steps[1].workflow?.phase, 'handoff')
  const task = { run: result, active: false } as Parameters<typeof RunProgress>[0]['task']
  const html = renderToStaticMarkup(createElement(RunProgress, { task }))
  assert.match(html, /角色间工作流.*格式校验/s)
  assert.match(html, /hr-state">校验未通过/)
  assert.doesNotMatch(html, /未通过的上游结果/)
})
