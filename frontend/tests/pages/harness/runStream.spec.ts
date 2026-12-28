import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { createElement } from 'react'
import { renderToStaticMarkup } from 'react-dom/server'
import { harnessApi, type HarnessRun, type HarnessStep } from '@/api/harness'
import RunProgress from '@/pages/harness/RunProgress'
import { checkRun, followRun, InvalidRun, isActive, isWaiting, plazaReplyPreview } from '@/pages/harness/runStream'

const call: HarnessStep = {
  position: 1, kind: 'mcp.call', status: 'waiting_approval', node_id: 'planner', role_name: '计划员',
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

async function consume(body: string, status = 200, initial?: HarnessRun) {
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
    await followRun(client, 'run', new AbortController().signal, (next, preview) => {
      seen.push(checkRun(next, 'plaza', 'run', 'conversation', preview))
      return true
    }, initial)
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
    { operation_id: 2018301 }, { duration_ms: -1 }, { approval_status: {} }, { node_id: '' }, { node_id: 1 },
  ]) {
    const malformed = run('waiting_approval', { ...call, ...patch } as unknown as HarnessStep)
    assert.throws(() => checkRun(malformed, 'plaza'), InvalidRun)
  }
})

test('旧模型轮次接收独立增量，重连时从完整快照开始', async () => {
  const original = run('running', {
    position: 1, kind: 'agent.turn', status: 'running', node_id: 'root', role_name: '主智能体',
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

test('广场按步骤核对角色，已完成的步骤只展示快照正文，后续主智能体增量继续接收', async () => {
  const child = { position: 0, kind: 'agent.turn', node_id: 'planner', role_name: '计划员', is_main_role: false }
  const tool = { position: 1, kind: 'mcp.call', node_id: 'root', role_name: '主智能体' }
  const root = { ...tool, node_id: 'coordinator', is_main_role: true, kind: 'agent.turn', position: 2 }
  const result = { ...child, status: 'succeeded', is_role_result: true, text: '计划' }
  const invoked = { ...tool, status: 'succeeded', is_role_result: false }
  const current = { ...run('running'), include_steps: true, stream: true, steps: [
    { ...result, task_id: 'p', parent_id: 'root', thinking: '检查' },
    { ...invoked, task_id: 'root', parent_id: '' },
    { ...root, task_id: 'root', parent_id: '', status: 'running', is_role_result: false },
  ] }
  const snapshot = frame('run.snapshot', current)
  const done = 'event: step.completed\n' + frame('step.completed', result)
  const delta = frame('step.delta', { ...root, text: '汇总' })
  const rows = await consume(snapshot + done + done + frame('step.completed', invoked) +
    frame('step.thinking', { ...root, text: '核对' }) + delta)
  assert.equal(rows.length, 3)
  assert.deepEqual(rows[2].steps[0], current.steps[0])
  assert.equal(rows[2].steps[2].thinking, '核对')
  assert.equal(rows[2].steps[2].text, '汇总')
  assert.deepEqual(await consume(snapshot + 'event: run.completed\n' + delta), [current])
  for (const patch of [{ node_id: 'root' }, { is_main_role: true }, { role_name: '主智能体' }, { kind: 'workflow' }, { position: 2 },
    { status: 'running' }, { is_role_result: false }, { text: '其他正文' }, { text: undefined }]) {
    assert.deepEqual(await consume(snapshot + frame('step.completed', { ...result, ...patch }) + delta), [current])
  }
  for (const type of ['step.delta', 'step.thinking']) {
    for (const patch of [{ node_id: 'planner' }, { is_main_role: false }, { role_name: '计划员' }, { node_id: undefined }, { kind: 'mcp.call' }]) {
      assert.deepEqual(await consume(snapshot + frame(type, { ...root, ...patch, text: '误投' })), [current])
    }
  }
  const invalid = run('running', { ...current.steps[0], is_role_result: 'false' } as unknown as HarnessStep)
  assert.throws(() => checkRun(invalid, 'plaza'), InvalidRun)
})

test('广场把主角色的公开增量逐段预览在气泡里，调用工具时撤回，完成时只取正式回答', async () => {
  const source = { position: 1, kind: 'agent.turn', node_id: 'coordinator', role_name: '主智能体', is_main_role: true }
  const root = { ...source, task_id: 'r', parent_id: '', status: 'running' }
  const child = { ...root, position: 0, task_id: 'c', parent_id: 'r', node_id: 'child', role_name: '子角色',
    is_main_role: false, status: 'succeeded', text: '子角色正文' }
  const current = { ...run('running'), stream: true, include_steps: true, steps: [child, root] }
  const snapshot = frame('run.snapshot', current)
  const delta = (text: string) => frame('step.delta', { ...source, text })
  const tool = { ...current, steps: [child, { ...root, text: '正在查询', status: 'succeeded' },
    { ...root, position: 2, kind: 'mcp.call' }] }
  const seen = await consume(snapshot + frame('step.thinking', { ...source, text: '单独的思考' }) +
    delta('正在') + delta('查询') + frame('run.snapshot', tool))
  assert.deepEqual(seen.map(plazaReplyPreview), [undefined, undefined, { text: '正在', position: 1 },
    { text: '正在查询', position: 1 }, undefined])
  assert.ok(seen.every(row => row.answer === ''))
  const render = (row: HarnessRun) => renderToStaticMarkup(createElement(RunProgress, {
    task: { run: row, active: true } as Parameters<typeof RunProgress>[0]['task'],
    previewPosition: plazaReplyPreview(row)?.position,
  }))
  const live = render(seen[3])
  assert.match(live, /子角色正文.*单独的思考/s)
  assert.doesNotMatch(live, /正在查询/)
  assert.match(render(seen[4]), /正在查询/)

  const done = { ...current, status: 'succeeded', answer: '正式回答', steps: [{ ...root, status: 'succeeded', text: '正式回答' }] }
  const retried = await consume(snapshot + delta('旧片段') + snapshot + delta('新片段') + frame('run.snapshot', done))
  assert.deepEqual(retried.map(row => plazaReplyPreview(row)?.text), [undefined, '旧片段', undefined, '新片段', undefined])
  assert.equal(retried[4].answer, '正式回答')
})

test('广场步骤预览排除子角色、未确认的主角色、受保护正文和非生成状态', () => {
  const main = { position: 0, kind: 'agent.turn', status: 'running', node_id: 'root', is_main_role: true,
    role_name: '主智能体', task_id: 'r', parent_id: '', text: '<think>思考</think>公开片段' }
  const live = { ...run('running', main), stream: true, include_steps: true }
  assert.deepEqual(plazaReplyPreview(live), { text: '公开片段', position: 0 })
  for (const patch of [{ parent_id: 'other' }, { is_main_role: false }, { is_main_role: undefined },
    { status: 'succeeded' }, { kind: 'workflow' }, { kind: 'mcp.call' }, { text: '<think>尚未结束' }]) {
    assert.equal(plazaReplyPreview({ ...live, steps: [{ ...main, ...patch }] }), undefined)
  }
  for (const patch of [{ origin: 'debug' as const }, { stream: false }, { include_steps: undefined }, { previews_hidden: true }]) {
    assert.equal(plazaReplyPreview({ ...live, ...patch }), undefined)
  }
  for (const status of ['paused', 'waiting_approval', 'failed', 'canceled', 'needs_reconciliation', 'succeeded'] as const) {
    assert.equal(plazaReplyPreview({ ...live, status }), undefined)
  }
})

test('广场关闭过程输出时只接受本次运行的回答片段，结束、重连和失败均以完整快照为准', async () => {
  const current = { ...run('running'), stream: true, include_steps: false, steps: [] }
  const meta = { run_id: 'run', conversation_id: 'conversation', include_steps: false }
  const start = frame('run.started', meta)
  const read = (body: string) => consume(body, 200, current)
  await assert.rejects(read(frame('run.started', { ...meta, conversation_id: 'other' })), InvalidRun)
  await assert.rejects(read(frame('run.started', { ...meta, include_steps: true })), InvalidRun)
  const delta = frame('message.delta', { text: '临时' })
  const final = frame('run.completed', { ...current, status: 'succeeded', answer: '完整回答' })
  const rows = await read(start + delta + frame('message.delta', { text: '片段' }) + final + delta)
  assert.deepEqual(rows.map(row => row.answer), ['', '临时', '临时片段', '完整回答'])
  assert.deepEqual(rows.map(row => plazaReplyPreview(row)?.text), [undefined, '临时', '临时片段', undefined])
  assert.ok(rows.every(row => !row.steps.length))
  assert.equal(rows[rows.length - 1].status, 'succeeded')
  assert.deepEqual(await consume(delta), [])
  assert.deepEqual((await read(start + delta + start + delta)).map(row => row.answer), ['', '临时', '', '临时'])
  await assert.rejects(read(start + frame('message.delta', { text: '误投' }, 'other')), InvalidRun)
  const hidden = (body: string) => consume(start + body, 200, { ...current, previews_hidden: true })
  assert.equal((await hidden(delta)).length, 1)
  const published = frame('run.completed', { ...current, status: 'succeeded', answer: '审核后回答', previews_hidden: true })
  assert.deepEqual((await hidden(delta + published)).map(row => row.answer), ['', '审核后回答'])
  const bad = await read(start + frame('step.delta', { position: 1, text: '内部正文' }))
  assert.equal(bad.length, 1)
  for (const status of ['failed', 'paused', 'canceled', 'waiting_approval'] as const) {
    const result = await read(start + delta + frame('run.' + status, { ...current, status }) + delta)
    assert.equal(result[result.length - 1].status, status)
    assert.equal(result[result.length - 1].answer, '')
  }
})

test('显式关闭过程和非流式等待期间隐藏步骤，开启后可查看终态，旧发布与编排调试沿用原行为', async () => {
  const step = { ...call, kind: 'agent.turn', status: 'running', text: '候选正文', thinking: '思考内容', assignment: '委派' }
  const active = run('running', step)
  const finished = { ...run('succeeded', step), answer: '完成' }
  for (const async of [false, true]) {
    for (const include_steps of [false, true]) {
      const flags = { include_steps, stream: false, async }
      const waiting = checkRun({ ...active, ...flags, answer: '候选正文' }, 'plaza')
      assert.deepEqual(waiting.steps, [])
      assert.equal(waiting.answer, '')
      const result = checkRun({ ...finished, ...flags }, 'plaza')
      assert.equal(result.answer, '完成')
      assert.deepEqual(result.steps, include_steps ? [step] : [])
    }
  }
  const legacy = { ...active, stream: false }
  assert.deepEqual(checkRun(legacy, 'plaza').steps, [step])
  const debug = { ...active, origin: 'debug' as const, conversation_id: '', include_steps: false }
  assert.deepEqual(checkRun(debug, 'debug').steps, [step])
  const visible = { ...active, include_steps: true, stream: true }
  const rows = await consume(frame('run.started', { run_id: 'run', conversation_id: 'conversation', include_steps: true }) + frame('run.snapshot', visible) +
    frame('step.thinking', { position: 1, text: '补充' }) + frame('step.delta', { position: 1, text: '！' }) +
    frame('run.snapshot', { ...finished, include_steps: true, stream: true }) +
    frame('run.completed', { ...finished, include_steps: true, stream: true, steps: [] }), 200, visible)
  assert.equal(rows[2].steps[0].thinking, '思考内容补充')
  assert.equal(rows[2].steps[0].text, '候选正文！')
  assert.equal(rows[3].status, 'succeeded')
  assert.equal(rows.length, 4)
  assert.deepEqual(rows[3].steps, [step])
  for (const patch of [{ include_steps: 1 }, { include_steps: null }, { async: 'yes' }, { stream: 1 }, { stream: true, async: true }]) {
    assert.throws(() => checkRun({ ...active, ...patch } as HarnessRun, 'plaza'), InvalidRun)
  }
})

test('关闭过程输出仍能审批、暂停、取消及查看错误，成功后收起全部过程信息', () => {
  const leak = { ...call, kind: 'agent.turn', text: '泄露正文', thinking: '泄露思考', assignment: '泄露委派' }
  const render = (input: HarnessRun) => {
    const row = checkRun({ ...input, include_steps: false, steps: [leak, input.steps[0]] }, 'plaza')
    const task = { run: row, active: isActive(row) } as Parameters<typeof RunProgress>[0]['task']
    const html = renderToStaticMarkup(createElement(RunProgress, { task }))
    assert.doesNotMatch(html, /协作记录|泄露|hr-transcript|思考过程/)
    return html
  }
  assert.equal(render(run('succeeded')), '')
  assert.match(render(run('waiting_approval')), /等待审批.*暂停.*取消.*create_event.*批准本次/s)
  assert.match(render(run('paused')), /已暂停.*继续.*取消/s)
  assert.match(render({ ...run('failed'), error_code: 'mcp_error' }), /MCP 工具调用失败/)
  assert.match(render({ ...run('failed'), error_code: 'invalid_checkpoint' }), /无法读取任务状态.*服务版本/)
  assert.match(render({ ...run('running'), async: true }), /已受理.*运行 ID.*run/s)
  assert.match(render(run('running')), /等待.*结果/)
})

test('工作流进度仅接收公开快照，不拼接工作流正文或推理增量，异常字段拒绝回放', async () => {
  const workflow = { name: '内容检查', phase: 'manual' as const, version_id: '77', binding_id: 'check', reused: true, duration_ms: 0 }
  const step = { position: 1, kind: 'workflow', status: 'running', node_id: 'audit', role_name: '主智能体', task_id: 'root', parent_id: '', workflow }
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
  const model = { position: 1, kind: 'agent.turn', status: 'running', node_id: 'planner', role_name: '计划员',
    task_id: 'a', parent_id: 'root', text: '候选', thinking: '过程', assignment: '草稿' }
  const pending = { ...run('running', model), previews_hidden: true, answer: '未完成' }
  const delta = frame('step.delta', { position: 1, text: '片段' })
  const [first, next] = await consume(frame('run.snapshot', pending) + delta)
  assert.equal(first.answer, '')
  assert.equal(first.steps[0].text, undefined)
  assert.equal(first.steps[0].thinking, undefined)
  assert.equal(first.steps[0].assignment, undefined)
  assert.equal(next, undefined)
  const post = { ...model, position: 2, kind: 'workflow', node_id: 'check_text',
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
      position: 0, kind: 'workflow', status: 'succeeded', node_id: 'check_order', role_name: '主智能体',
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
  const model = { position: 1, kind: 'agent.turn', status: 'succeeded', node_id: 'root', role_name: '主角色',
    task_id: 'root', parent_id: '', text: '未通过的上游结果', thinking: '草稿' }
  const check: HarnessStep = { position: 2, kind: 'workflow', status: 'failed', node_id: 'format_check', role_name: '核对员',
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

test('纯图任务恢复校验附件，重试签名绑定图片和顺序，空数组与不传等价', async () => {
  const { submissionSignature } = await import('@/pages/harness/runStream')
  const refs = ['file_a', 'file_b'].map(file_id => ({ type: 'image' as const, file_id }))
  const sign = (images?: typeof refs) => submissionSignature('', 1, 'c', undefined, undefined, undefined, images)
  assert.notEqual(sign(refs), sign(refs.slice().reverse()))
  assert.notEqual(sign(refs), sign(refs.slice(1)))
  assert.equal(sign([]), sign())
  const original = { ...run('queued'), query: '', attachments: refs.map(item => ({ ...item, width: 1, height: 1,
    size_bytes: 10, mime_type: 'image/png', expires_at: Date.now() + 5000, expired: false })) }
  assert.deepEqual(checkRun(original, 'plaza').attachments, original.attachments)
  assert.throws(() => checkRun({ ...original, attachments: [] }, 'plaza'), InvalidRun)
  assert.throws(() => checkRun({ ...original, attachments: [{ ...original.attachments[0], file_id: '' }] }, 'plaza'), InvalidRun)
})

test('恢复纯文件任务和旧文档历史，失败提示与重试签名保留实际附件类型', async () => {
  const { submissionSignature } = await import('@/pages/harness/runStream')
  const file = { type: 'file' as const, file_id: 'file_a', mime_type: 'application/octet-stream', name: '测试.txt',
    size_bytes: 10, expires_at: Date.now() + 5000, expired: false }
  const failed = { ...run('failed'), query: '', attachments: [file], error_code: 'file_unavailable' }
  const [result] = await consume(frame('run.snapshot', failed))
  assert.equal(result.attachments?.[0].type, 'file')
  assert.deepEqual(checkRun({ ...failed, origin: 'debug', conversation_id: '' }, 'debug').attachments, [file])
  const task = { run: result, active: false } as Parameters<typeof RunProgress>[0]['task']
  const render = (error_code: string) => renderToStaticMarkup(createElement(RunProgress, { task: { ...task, run: { ...result, error_code } } }))
  assert.match(render('file_unavailable'), /文件不可用.*重新上传/)
  assert.match(render('file_tools_unsupported'), /模型不支持文件工具调用/)
  const old = { ...file, type: 'document' as const, text_bytes: 10 }
  assert.deepEqual(checkRun({ ...failed, attachments: [old] }, 'plaza').attachments, [old])
  const sign = (type: 'image' | 'document' | 'file') => submissionSignature('', 1, 'c', undefined, undefined, undefined,
    [{ type, file_id: file.file_id }])
  assert.notEqual(sign('image'), sign('file'))
  assert.notEqual(sign('file'), sign('document'))
})
