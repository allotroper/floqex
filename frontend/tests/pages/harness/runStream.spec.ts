import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { harnessApi, type HarnessRun, type HarnessStep } from '@/api/harness'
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
      checkRun(next, 'plaza', 'run', 'conversation')
      seen.push(next)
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
