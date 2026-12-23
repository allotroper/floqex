import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { runInNewContext } from 'node:vm'
import type { ApiKey, ReleasedAgent, WorkflowInputField } from '@/api/apiManagement'
import { agentsFor, emptyParams, exampleCode, followUpParams, operationsFor, paramsForAgent, sampleParams } from '@/pages/api-management/operations'

const apps: ReleasedAgent[] = [
  { id: '1700000000000000001', mode: 'workflow', name: '工作流' },
  { id: '1700000000000000002', mode: 'harness', name: '协作' },
  { id: '1700000000000000003', mode: 'workflow', name: '其他' },
]
const grant: ApiKey = {
  id: '123', name: '测试', masked_key: 'flq_demo••••demo', enabled: true, issuer_valid: true,
  revision: 2, created_at: '', app_ids: [apps[0].id], scopes: ['agents:run', 'runs:read'],
}
const base = 'https://gateway.example.com:8443/gateway/api/v1/external'
const streamAccept = 'text/event-stream, application/json'

test('按 Key 的权限筛选，工作流重新发布后仍可回查旧异步记录，失效或下架时不扩大授权', () => {
  const available = (key?: ApiKey) => operationsFor(apps, key).map(op => op.id)
  assert.deepEqual(available(), ['run', 'list', 'result', 'decide'])
  assert.deepEqual(available(grant), ['run', 'result'])
  assert.deepEqual(agentsFor('run', apps), apps)
  assert.deepEqual(agentsFor('run', apps, grant), [apps[0]])
  assert.deepEqual(agentsFor('result', apps, grant), [apps[0]])
  const harness = { ...grant, app_ids: [apps[1].id] }
  assert.deepEqual(available(harness), ['run', 'result'])
  const both = { ...grant, app_ids: [apps[0].id, apps[1].id] }
  assert.deepEqual(agentsFor('run', apps, both), apps.slice(0, 2))
  assert.deepEqual(agentsFor('result', apps, both), apps.slice(0, 2))
  assert.deepEqual(available({ ...both, scopes: ['agents:run'] }), ['run'])
  assert.deepEqual(available({ ...harness, scopes: ['runs:read'] }), ['result'])
  assert.deepEqual(available({ ...harness, scopes: ['agents:read'] }), ['list'])
  for (const changes of [{ app_ids: ['100'] }, { enabled: false }, { issuer_valid: false }]) {
    assert.deepEqual(available({ ...grant, ...changes }), [])
  }
})

test('全部智能体授权随发布目录变化，接口权限仍独立生效，空目录只能列出智能体', () => {
  const all = { ...grant, all_apps: true, app_ids: [], scopes: ['agents:read', 'agents:run', 'runs:read'] }
  const later = [...apps, { ...apps[1], id: '999', name: '新发布' }]
  assert.deepEqual(agentsFor('run', apps, all), apps)
  assert.deepEqual(agentsFor('result', later, all), later)
  assert.deepEqual(agentsFor('run', later.slice(1), all), later.slice(1))
  assert.deepEqual(operationsFor([], all).map(op => op.id), ['list'])
  assert.deepEqual(operationsFor(later, all).map(op => op.id), ['run', 'list', 'result'])
  const readOnly = { ...all, scopes: ['agents:read'] }
  assert.deepEqual(operationsFor(later, readOnly).map(op => op.id), ['list'])
  assert.deepEqual(agentsFor('run', later, readOnly), [])
  assert.deepEqual(agentsFor('result', later, readOnly), [])
  for (const restricted of [grant, { ...grant, all_apps: false }]) {
    assert.deepEqual(agentsFor('run', later, restricted), [apps[0]])
  }
})

test('按行授权时调用、列出和查询独立生效，不能借用其他智能体的接口权限', () => {
  const [runner, history, listed] = apps
  const key = {
    ...grant, scopes: [], all_apps: false, app_ids: [],
    app_scopes: { [runner.id]: ['agents:run'], [history.id]: ['runs:read'] },
  }
  assert.deepEqual(operationsFor(apps, key).map(op => op.id), ['run', 'result'])
  assert.deepEqual(agentsFor('run', apps, key), [runner])
  assert.deepEqual(agentsFor('result', apps, key), [history])
  assert.deepEqual(operationsFor([listed], key), [])
  const withList = { ...key, app_scopes: { ...key.app_scopes, [listed.id]: ['agents:read'] } }
  assert.deepEqual(operationsFor(apps, withList).map(op => op.id), ['run', 'list', 'result'])
  assert.deepEqual(operationsFor([], withList).map(op => op.id), ['list'])
  assert.deepEqual(agentsFor('list', apps, withList), [])
  assert.deepEqual(agentsFor('run', apps, withList), [runner])
  assert.deepEqual(agentsFor('result', apps, withList), [history])
  assert.deepEqual(operationsFor([runner, listed], withList).map(op => op.id), ['run', 'list'])
  for (const change of [
    { all_apps: true }, { app_ids: [listed.id] }, { scopes: ['agents:run'] },
    { app_scopes: { ...withList.app_scopes, [runner.id]: [] } }, { enabled: false }, { issuer_valid: false },
  ]) {
    const invalid = { ...withList, ...change }
    assert.deepEqual(operationsFor(apps, invalid), [])
    assert.deepEqual(agentsFor('run', apps, invalid), [])
    assert.deepEqual(agentsFor('result', apps, invalid), [])
  }
})

test('失效、停用或授权范围异常时调试器不展示任何授权接口与智能体', () => {
  const all = { ...grant, all_apps: true, app_ids: [], scopes: ['agents:read', 'agents:run', 'runs:read'] }
  for (const change of [
    { enabled: false }, { issuer_valid: false }, { all_apps: false }, { all_apps: undefined }, { all_apps: 'true' },
    { app_ids: [apps[0].id] }, { app_ids: undefined }, { app_ids: null },
    { scopes: null }, { scopes: 'agents:run' }, { scopes: ['agents:run', 'agents:run'] }, { scopes: ['agents:read', 'unknown'] },
  ]) {
    const invalid = { ...all, ...change } as ApiKey
    assert.deepEqual(operationsFor(apps, invalid), [])
    assert.deepEqual(agentsFor('run', apps, invalid), [])
    assert.deepEqual(agentsFor('result', apps, invalid), [])
  }
})

test('代码示例使用实际路径和原始问题，单引号转义，密钥从环境变量读取', () => {
  const params = { ...paramsForAgent(apps[1]), query: "  Bob's\n反馈  ", requestId: 'meeting-01' }
  const { curl, node } = exampleCode(base, 'run', params)
  for (const code of [curl, node]) {
    assert.ok(code.includes(base + '/agents/' + apps[1].id + '/runs'))
    assert.match(code, /FLOQEX_API_KEY/)
    assert.ok(code.includes('meeting-01'))
    assert.doesNotMatch(code, /"conversation_id":/)
  }
  assert.ok(curl.includes("  Bob'\\''s\\n反馈  "))
  assert.ok(node.includes(JSON.stringify(params.query)))
  assert.ok(!exampleCode(base, 'list', params).curl.includes(' -d '))
})

test('调试参数缺失或运行 ID 不是数字时，代码示例只使用安全的路径占位符', () => {
  const { curl, node } = exampleCode(base, 'result', { ...emptyParams, runId: 'bad/path?value' })
  assert.ok(curl.includes('/agents/$AGENT_ID/runs/$RUN_ID'))
  assert.ok(node.includes('process.env.AGENT_ID'))
  assert.ok(node.includes('process.env.RUN_ID'))
  assert.ok(!curl.includes('bad/path') && !node.includes('bad/path'))
})

function eventStream(events: unknown[], named = false) {
  const text = events.map(event => (named ? 'event: ' + (event as { type: string }).type + '\r\n' : '') +
    'data: ' + JSON.stringify(event) + '\r\n\r\n').join('')
  const bytes = new TextEncoder().encode(': keepalive\n\n' + text)
  return new Response(new ReadableStream({
    start(controller) {
      for (const byte of bytes) controller.enqueue(Uint8Array.of(byte))
      controller.close()
    },
  }), { headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
}

async function runStreamExample(node: string, response: Response, progress: string[] = []) {
  let preview = ''
  let answer = ''
  let conversationId = ''
  let request = ''
  await runInNewContext('(async () => {\n' + node + '\n})()', {
    TextDecoderStream,
    console: {
      error: (message: string) => progress.push(message),
      log: (label: string, value: string) => {
        if (label.includes('会话 ID')) conversationId = value
        else answer = value
      },
    },
    process: { env: {}, stdout: { write: (text: string) => { preview += text } } },
    fetch: (_url: string, init: { body: string }) => {
      request = init.body
      return response
    },
  })
  return { preview, answer, conversationId, body: JSON.parse(request) }
}

test('统一调用按发布配置生成流式示例，跨字节显示增量并读取最终回答', async () => {
  for (const agent of apps.slice(0, 2)) {
    const params = { ...paramsForAgent({ ...agent, stream: true }), query: '总结', conversationId: '123', requestId: 'retry' }
    const { curl, node } = exampleCode(base, 'run', params)
    assert.match(curl, /^curl -N /)
    assert.doesNotMatch(curl, /"stream"|"mode"/)
    const nonStreaming = exampleCode(base, 'run', { ...params, stream: false })
    if (agent.mode === 'workflow') assert.doesNotMatch(nonStreaming.curl, / -N |progress=steps/)
    else assert.equal(nonStreaming.curl, curl)
    assert.equal(nonStreaming.node, node, '目录配置变化后仍应按实际响应头读取')
    assert.doesNotMatch(exampleCode(base, 'result', params).node, /TextDecoderStream/)
    const workflow = agent.mode === 'workflow'
    const ids = { run_id: workflow ? 'workflow-id' : '782', conversation_id: '123' }
    const response = eventStream([
      { type: 'run.started', data: ids },
      { type: 'message.delta', data: { text: '片' } },
      { type: 'message.delta', data: { text: '段' } },
      { type: 'run.completed', data: { ...ids, status: 'succeeded', answer: '最终内容' } },
    ])
    const body = { query: '总结', conversation_id: '123', request_id: 'retry' }
    assert.deepEqual(await runStreamExample(node, response), { preview: '片段', answer: '最终内容', conversationId: '123', body })
    const replay = eventStream([
      { type: 'run.started', data: ids },
      { type: 'run.completed', data: { ...ids, status: 'succeeded', answer: '最终内容' } },
    ])
    assert.deepEqual(await runStreamExample(node, replay), { preview: '', answer: '最终内容', conversationId: '123', body })
    const json = Response.json({ status: 0, data: { ...ids, status: 'succeeded', answer: '直接返回' } })
    assert.deepEqual(await runStreamExample(node, json), { preview: '', answer: '直接返回', conversationId: '123', body })
    const mismatch = Response.json({ status: 0, data: { ...ids, conversation_id: '456', status: 'succeeded', answer: '其他会话' } })
    await assert.rejects(runStreamExample(node, mismatch), /会话 ID 不匹配/)
  }
})

test('Harness 关闭过程时示例只拼接回答片段，并以完成事件为准', async () => {
  const params = { ...paramsForAgent(apps[1]), query: '总结' }
  const { curl, node } = exampleCode(base, 'run', params)
  assert.ok(curl.includes("-H 'Accept: " + streamAccept + "'"))
  assert.ok(node.includes('Accept: "' + streamAccept + '"'))
  assert.equal(exampleCode(base, 'run', { ...params, stream: undefined }).node, node)
  const ids = { run_id: '123', conversation_id: '789', include_steps: false }
  const start = { type: 'run.started', run_id: ids.run_id, data: ids }
  const delta = { type: 'message.delta', run_id: ids.run_id, data: { text: '预览' } }
  const end = { type: 'run.completed', run_id: ids.run_id, data: { ...ids, status: 'succeeded', answer: '最终内容' } }
  const steps: string[] = []
  const result = await runStreamExample(node, eventStream([start, delta, end]), steps)
  assert.deepEqual(steps, [])
  assert.deepEqual(result, { preview: '预览', answer: '最终内容', conversationId: ids.conversation_id, body: { query: params.query } })
  await assert.rejects(runStreamExample(node, eventStream([start, delta])), /响应流中断/)
  await assert.rejects(runStreamExample(node, eventStream([start, { ...delta, run_id: '456' }, end])), /运行 ID 不匹配/)
})

test('Node.js 流式示例拒绝失败事件、运行 ID 不匹配、提前断流和 HTTP 错误', async () => {
  const { node } = exampleCode(base, 'run', paramsForAgent({ ...apps[1], stream: true }))
  const start = { type: 'run.started', data: { run_id: '123' } }
  const preview = { type: 'message.delta', data: { text: '部分回答' } }
  const failure = { type: 'run.failed', data: { run_id: '123', status: 'failed', error_code: 'run_error' } }
  const mismatch = { type: 'run.completed', data: { run_id: '456', status: 'succeeded', answer: '其他运行' } }
  await assert.rejects(runStreamExample(node, eventStream([start, preview, failure])), /run_error/)
  const data = { ...failure.data, error_code: 'mcp_error', tool_name: 'read_report', error_message: '请求过于频繁' }
  const json = Response.json({ status: 1, message: '运行失败', data }, { status: 502 })
  for (const response of [json, eventStream([start, { type: 'run.failed', data }])]) {
    await assert.rejects(runStreamExample(node, response), /mcp_error.*read_report.*请求过于频繁/)
  }
  await assert.rejects(runStreamExample(node, eventStream([start, preview, mismatch])), /运行 ID 不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([
    { type: 'run.started', data: { run_id: '123', conversation_id: '456' } },
    { type: 'run.completed', data: { run_id: '123', conversation_id: '789', status: 'succeeded', answer: '其他会话' } },
  ])), /会话 ID 不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, preview])), /响应流中断/)
  const error = Response.json({ status: 1, message: '无权限' }, { status: 403 })
  await assert.rejects(runStreamExample(node, error), /无权限/)
})

test('Node.js 示例收到待审批的 202、SSE 或 GET 响应后提示人工处理，停止轮询且不重新提交', async () => {
  const { node } = exampleCode(base, 'run', paramsForAgent(apps[1]))
  const ids = { run_id: '123', conversation_id: '789' }
  const data = { ...ids, status: 'waiting_approval' }
  const started = { type: 'run.started', data: ids }
  const waiting = { type: 'run.waiting_approval', data }
  const run = async (replies: Response[], expected = /待我审批/) => {
    const calls: string[] = []
    const output: string[] = []
    await runInNewContext('(async () => {\n' + node + '\n})()', {
      TextDecoderStream,
      console: { log: (...values: string[]) => output.push(values.join(' ')) },
      process: { env: {} },
      fetch: (_url: string, init: RequestInit) => {
        calls.push(init.method ?? 'GET')
        return replies.shift()
      },
    })
    assert.equal(replies.length, 0)
    assert.match(output.join(' '), /运行 ID 123/)
    assert.match(output.join(' '), expected)
    assert.doesNotMatch(output.join(' '), /最终回答|未获取到回答|运行失败/)
    return calls
  }
  assert.deepEqual(await run([Response.json({ status: 0, data }, { status: 202 })]), ['POST'])
  assert.deepEqual(await run([eventStream([started, waiting])]), ['POST'])
  const approvals = [{ tool_name: 'save_draft', effect: 'write', approval_id: '111', revision: 1, can_approve: true }]
  assert.deepEqual(await run([Response.json({ status: 0, data: { ...data, approvals } }, { status: 202 })],
    /save_draft write 审批 ID 111 版本 1.*提交审批决定/), ['POST'])
  assert.deepEqual(await run([
    Response.json({ status: 0, data: { ...ids, status: 'queued' } }, { status: 202 }),
    Response.json({ status: 0, data }),
  ]), ['POST', 'GET'])
  await assert.rejects(run([eventStream([started, { ...waiting, data: { ...data, run_id: '456' } }])]), /运行 ID 不匹配/)
  await assert.rejects(run([eventStream([started, { ...waiting, data: { ...data, status: 'succeeded' } }])]), /审批/)
})

test('Node.js 示例只在实际 HTTP 202 后使用原 Key 查询，重放也以 GET 的最终回答为准', async () => {
  const runId = '2000000000000000001'
  const conversationId = '2100000000000000002'
  const url = base + '/agents/' + apps[1].id + '/runs'
  async function invoke(status: string, results: Response[]) {
    const params = paramsForAgent({ ...apps[1], async: true })
    const { node, curl } = exampleCode(base, 'run', params)
    assert.doesNotMatch(curl, /"async"|"stream"|"mode"/)
    assert.equal(node, exampleCode(base, 'run', { ...params, async: false }).node)
    const calls: string[] = []
    const output: string[] = []
    await runInNewContext('(async () => {\n' + node + '\n})()', {
      process: { env: { FLOQEX_API_KEY: 'example' } },
      console: { log: (_: string, value: string) => output.push(value) },
      setTimeout: (done: () => void) => done(),
      fetch: (target: string, init: RequestInit) => {
        assert.equal(new Headers(init.headers).get('authorization'), 'Bearer example')
        calls.push(target)
        if (calls.length === 1) {
          assert.equal(target, url)
          assert.equal(init.method, 'POST')
          assert.equal(new Headers(init.headers).get('accept'), streamAccept)
          return Response.json({ status: 0, data: { run_id: runId, conversation_id: conversationId, status } }, { status: 202 })
        }
        assert.equal(target, url + '/' + runId)
        assert.equal(init.method ?? 'GET', 'GET')
        assert.equal(new Headers(init.headers).get('accept'), null)
        assert.equal(init.body, undefined)
        return results.shift()
      },
    })
    assert.equal(results.length, 0)
    return output
  }
  const response = (status: string, extra = {}) => Response.json({ status: 0, data: { run_id: runId, status, conversation_id: conversationId, ...extra } })
  const success = () => response('succeeded', { answer: '最终回答' })
  assert.deepEqual(await invoke('queued', [response('queued'), response('running'), success()]), [runId, conversationId, '最终回答'])
  assert.deepEqual(await invoke('succeeded', [success()]), [runId, conversationId, '最终回答'])
  await assert.rejects(invoke('queued', [response('succeeded', { conversation_id: '456', answer: '错误' })]), /会话 ID 不匹配/)
  await assert.rejects(invoke('queued', [response('failed', { error_code: 'run_failed' })]), /run_failed/)
  await assert.rejects(invoke('queued', [response('failed', {
    error_code: 'mcp_error', tool_name: 'read_report', error_message: '请求过于频繁',
  })]), /mcp_error.*read_report.*请求过于频繁/)
  await assert.rejects(invoke('queued', [response('succeeded', { run_id: '999', answer: '错误' })]), /运行 ID 不匹配/)
  await assert.rejects(invoke('queued', [Response.json({ status: 1, message: '无权限' }, { status: 403 })]), /无权限/)
})

const fields: WorkflowInputField[] = [
  { name: 'topic', type: 'string', required: true },
  { name: 'count', type: 'int', required: false, has_default: true },
  { name: 'score', type: 'float', required: false },
  { name: 'enabled', type: 'bool', required: false },
  { name: 'items', type: 'array', required: false },
  { name: 'metadata', type: 'object', required: false },
]
const workflow = { ...apps[0], input_fields: fields }

test('切换工作流和清空时只保留新选择的发布字段', () => {
  const draft = { ...paramsForAgent(workflow), async: true, query: '旧问题', inputs: { topic: '旧内容' }, conversationId: '123', requestId: 'old' }
  const next = { ...apps[2], stream: true, input_fields: [fields[1]] }
  for (const target of [workflow, next, apps[1], apps[2]]) {
    const reset = { ...draft, ...paramsForAgent(target) }
    assert.equal(reset.appId, target.id)
    assert.equal(reset.mode, target.mode)
    assert.equal(reset.stream, !!target.stream)
    assert.equal(reset.async, !!target.async)
    assert.deepEqual(reset.inputFields, target.input_fields)
    assert.equal(reset.inputs, undefined)
    assert.equal(reset.conversationId, '')
    assert.equal(reset.requestId, '')
    assert.equal(reset.query, '')
    assert.doesNotMatch(exampleCode(base, 'run', reset).curl, /旧内容|旧问题/)
  }
  assert.equal(sampleParams('harness', fields).inputs, undefined)
})

async function checkExamples(code: ReturnType<typeof exampleCode>, expected: unknown) {
  assert.equal(code.error, '')
  const data = code.curl.match(/-d '(.*)'$/)
  assert.ok(data)
  assert.deepEqual(JSON.parse(data[1].split("'\\''").join("'")), expected)
  let body = ''
  await runInNewContext('(async () => {\n' + code.node + '\n})()', {
    process: { env: {} },
    fetch: (_url: string, init: { body: string }) => {
      body = init.body
      return Response.json({ status: 0, data: { status: 'succeeded', conversation_id: JSON.parse(body).conversation_id ?? '123', answer: '回答' } })
    },
  })
  assert.deepEqual(JSON.parse(body), expected)
}

test('Harness 首次调用省略会话，追问保留会话 ID 并清空旧的单次请求标识', async () => {
  const first = { ...paramsForAgent(apps[1]), query: '介绍产品', requestId: 'intro-01' }
  await checkExamples(exampleCode(base, 'run', first), { query: '介绍产品', request_id: 'intro-01' })
  const conversationId = '2100000000000000002'
  const followUp = followUpParams(first, conversationId)
  assert.equal(followUp.query, '')
  assert.equal(followUp.requestId, '')
  assert.equal(first.requestId, 'intro-01')
  assert.equal(followUp.appId, apps[1].id)
  const next = { ...followUp, query: '举例' }
  await checkExamples(exampleCode(base, 'run', next), { query: '举例', conversation_id: conversationId })
  await checkExamples(exampleCode(base, 'run', { ...next, requestId: 'intro-02' }), {
    query: '举例', conversation_id: conversationId, request_id: 'intro-02',
  })
})

test('工作流重试示例保留标识、原问题和自定义参数，追问仅沿用会话与参数', async () => {
  const first = {
    ...paramsForAgent(workflow), query: '  介绍产品  ', requestId: 'review-01',
    inputs: { topic: '产品', count: '0', metadata: '{"city":"杭州","rush":false}' },
  }
  const inputs = { topic: '产品', count: 0, metadata: { city: '杭州', rush: false } }
  await checkExamples(exampleCode(base, 'run', first), { query: first.query, request_id: first.requestId, inputs })
  const reordered = { ...first, inputs: { ...first.inputs, metadata: '{"rush":false,"city":"杭州"}' } }
  await checkExamples(exampleCode(base, 'run', reordered), { query: first.query, request_id: first.requestId, inputs })
  const next = followUpParams(first, '789')
  assert.equal(next.requestId, '')
  assert.equal(next.query, '')
  await checkExamples(exampleCode(base, 'run', { ...next, query: '举例' }), { query: '举例', conversation_id: '789', inputs })
  await checkExamples(exampleCode(base, 'run', { ...next, query: '举例', requestId: 'review-02' }), {
    query: '举例', request_id: 'review-02', conversation_id: '789', inputs,
  })
})

test('两类调用示例都保留合法的 128 字节请求标识，拒绝首尾空白、空字符和超限标识', async () => {
  const valid = '样'.repeat(42) + 'AB'
  for (const agent of apps.slice(0, 2)) {
    const params = { ...paramsForAgent(agent), query: '测试', requestId: valid }
    await checkExamples(exampleCode(base, 'run', params), { query: '测试', request_id: valid })
    for (const requestId of [' retry', 'retry ', '\t', 'a\0b', valid + 'x']) {
      const invalid = exampleCode(base, 'run', { ...params, requestId })
      assert.match(invalid.error, /request_id/)
      assert.equal(invalid.node, '')
      assert.equal(invalid.curl, '')
    }
  }
})

test('工作流代码示例按发布字段生成六种 JSON 类型，支持填入表单', async () => {
  const params = paramsForAgent(workflow)
  const sample = sampleParams('workflow', params.inputFields)
  const initial = exampleCode(base, 'run', params)
  assert.deepEqual(initial, exampleCode(base, 'run', { ...params, ...sample }))
  await checkExamples(initial, {
    query: sample.query,
    inputs: { topic: '示例文本', count: 3, score: 0.5, enabled: true, items: ['示例'], metadata: { key: 'value' } },
  })
  await checkExamples(exampleCode(base, 'run', { ...paramsForAgent(apps[2]), query: '简答' }), { query: '简答' })
  await checkExamples(exampleCode(base, 'run', { ...params, inputFields: fields.slice(1), query: '用默认值' }), { query: '用默认值' })
})

test('工作流示例保留显式空串、零值与特殊字段，拒绝非法草稿', async () => {
  const special: WorkflowInputField = { name: '__proto__', type: 'string', required: false }
  const params = {
    ...paramsForAgent(workflow), query: '推荐', conversationId: '123', inputFields: [...fields, special],
    inputs: {
      topic: '', count: '0', enabled: 'false', metadata: '{"__proto__":{"n":1}}', ['__proto__']: "Bob's",
    },
  }
  await checkExamples(exampleCode(base, 'run', params), {
    query: '推荐', conversation_id: '123',
    inputs: { topic: '', count: 0, enabled: false, metadata: { ['__proto__']: { n: 1 } }, ['__proto__']: "Bob's" },
  })
  assert.match(exampleCode(base, 'run', { ...params, mode: 'harness' }).error, /inputs/)
  const invalidInputs: Record<string, string>[] = [{}, { topic: '内容', items: '{' }]
  for (const inputs of invalidInputs) {
    const invalid = exampleCode(base, 'run', { ...params, inputs })
    assert.match(invalid.error, /topic|items/)
    assert.equal(invalid.node, '')
    assert.equal(invalid.curl, '')
  }
})

test('MCP 审批调试只展示在同一 Harness 上同时拥有运行和确认权限的 Key', () => {
  const key = { ...grant, app_ids: [], all_apps: false, scopes: [], app_scopes: {
    [apps[0].id]: ['agents:run', 'runs:approve'], [apps[1].id]: ['runs:approve'],
  } }
  assert.deepEqual(agentsFor('decide', apps), [apps[1]])
  assert.deepEqual(agentsFor('decide', apps, key), [])
  assert.deepEqual(operationsFor(apps, key).map(op => op.id), ['run'])
  key.app_scopes[apps[1].id].push('agents:run')
  assert.deepEqual(operationsFor(apps, key).map(op => op.id), ['run', 'decide'])
  assert.deepEqual(agentsFor('decide', apps, key), [apps[1]])
  const { curl, node } = exampleCode(base, 'decide', emptyParams)
  assert.ok(curl.includes('/agents/$AGENT_ID/runs/$RUN_ID/approvals/$APPROVAL_ID'))
  assert.match(node, /process.env.RUN_ID.*process.env.APPROVAL_ID/)
  assert.ok(curl.includes('"decision":"reject"'))
  const filled = exampleCode(base, 'decide', { ...paramsForAgent(apps[1]), runId: '123', approvalId: '456',
    commandId: 'example', revision: '2', decision: 'approve' })
  assert.ok(filled.curl.includes('/runs/123/approvals/456'))
  assert.ok(filled.curl.includes('"expected_revision":2'))
  assert.ok(filled.curl.includes('"decision":"approve"'))
  assert.ok(!filled.curl.includes('query'))
})

test('批准和恢复 GET 的可执行示例只读本次响应，支持 SSE、再次待审批和 JSON 回退', async () => {
  const params = {
    ...paramsForAgent(apps[1]), runId: '123', approvalId: '456', decision: 'approve' as const,
    revision: '2', commandId: 'approve-once', conversationId: '789', requestId: 'old-request',
  }
  const accept = streamAccept
  const ids = { run_id: '123', conversation_id: '789' }
  const started = { type: 'run.started', data: ids }
  const preview = { type: 'message.delta', data: { text: '预览' } }
  const answer = { ...ids, status: 'succeeded', answer: '完整回答' }
  const completed = { type: 'run.completed', data: answer }
  const waiting = { type: 'run.waiting_approval', data: { ...ids, status: 'waiting_approval',
    approvals: [{ tool_name: 'review', effect: 'write', approval_id: '457', revision: 1, can_approve: true }] } }
  const failed = { type: 'run.failed', data: { ...ids, status: 'failed', error_code: 'mcp_error', error_message: '上游失败' } }
  const reply = (data: unknown) => Response.json({ status: 0, data })

  for (const id of ['result', 'decide'] as const) {
    const decide = id === 'decide'
    // The current release can be non-streaming even if the original used SSE.
    const { curl, node } = exampleCode(base, id, { ...params, resumeStream: !decide })
    const url = base + '/agents/' + apps[1].id + '/runs/123' + (decide ? '/approvals/456' : '')
    assert.match(curl, /^curl -N -i /)
    assert.ok(curl.includes(url) && curl.includes(" -H 'Accept: " + accept + "'"))
    assert.doesNotMatch(curl + node, /old-request|request_id|readAsyncResult|setTimeout/)
    if (!decide) assert.doesNotMatch(curl + node, /command_id|expected_revision|approve-once/)
    async function run(response: Response) {
      const output: string[] = []
      let requests = 0
      await runInNewContext('(async () => {\n' + node + '\n})()', {
        TextDecoderStream,
        process: { env: { FLOQEX_API_KEY: 'example' }, stdout: { write: (s: string) => output.push(s) } },
        console: { log: (...values: string[]) => output.push(values.join(' ')), error: (message: string) => output.push(message) },
        fetch: (target: string, init: RequestInit) => {
          assert.equal(++requests, 1)
          assert.equal(target, url)
          assert.equal(init.method, decide ? 'POST' : 'GET')
          const headers = new Headers(init.headers)
          assert.equal(headers.get('authorization'), 'Bearer example')
          assert.equal(headers.get('accept'), accept)
          if (decide) assert.deepEqual(JSON.parse(String(init.body)), {
            decision: 'approve', command_id: 'approve-once', expected_revision: 2,
          })
          else assert.equal(init.body, undefined)
          return response
        },
      })
      assert.equal(requests, 1)
      return output.join(' ')
    }
    assert.match(await run(eventStream([started, preview, completed])), /预览.*会话 ID 789.*最终回答 完整回答/s)
    await assert.rejects(run(eventStream([started, { ...preview, run_id: '555' }, completed])), /运行 ID 不匹配/)
    assert.match(await run(eventStream([started, completed])), /最终回答 完整回答/)
    assert.match(await run(eventStream([started, waiting])), /等待审批.*审批 ID 457.*核对后提交审批决定/)
    await assert.rejects(run(eventStream([started, failed])), /mcp_error.*上游失败/)
    await assert.rejects(run(eventStream([started, preview])), /响应流中断/)
    await assert.rejects(run(eventStream([{ ...started, data: { ...ids, run_id: '555' } }])), /运行 ID 不匹配/)
    await assert.rejects(run(Response.json({ status: 1, message: '无权限' }, { status: 403 })), /无权限/)
    await assert.rejects(run(reply({ ...answer, run_id: '555' })), /运行 ID 不匹配/)
    if (decide) {
      const receipt = { run_id: '123', approval_id: '456', status: 'approved' }
      assert.match(await run(reply(receipt)), /已批准.*查询结果 123/)
      await assert.rejects(run(reply({ ...receipt, approval_id: '457' })), /审批回执不匹配/)
    } else {
      assert.match(await run(reply(answer)), /最终回答 完整回答/)
      assert.match(await run(reply({ ...ids, status: 'running' })), /运行尚未完成/)
      assert.match(await run(reply(waiting.data)), /等待审批.*审批 ID 457/)
      await assert.rejects(run(reply(failed.data)), /mcp_error.*上游失败/)
    }
  }
  for (const { curl, node } of [
    exampleCode(base, 'decide', { ...params, decision: 'reject' }),
    exampleCode(base, 'result', params),
    exampleCode(base, 'result', { ...params, mode: 'workflow', resumeStream: true }),
  ]) {
    assert.doesNotMatch(curl + node, /text\/event-stream|TextDecoderStream| -N /)
  }
})

test('Harness 示例使用通用 Accept，按快照增量显示过程，思考不写入回答，JSON 保留步骤', async () => {
  const params = { ...paramsForAgent({ ...apps[1], stream: true, include_steps: true }), query: '整理' }
  assert.equal(params.include_steps, true)
  assert.equal(paramsForAgent({ ...apps[1], include_steps: false }).include_steps, false)
  assert.equal(paramsForAgent(apps[1]).include_steps, undefined)
  assert.equal(paramsForAgent(apps[0]).include_steps, undefined)
  for (const include_steps of [undefined, true, false]) {
    for (const id of ['run', 'result', 'decide'] as const) {
      const code = exampleCode(base, id, { ...params, include_steps, runId: '12', approvalId: '34', commandId: 'once',
        decision: 'approve', resumeStream: true })
      assert.match(code.curl, /Accept: text\/event-stream, application\/json/)
      assert.doesNotMatch(code.curl, /include_steps/)
      assert.doesNotMatch(code.curl + code.node, /progress=steps|run\.progress|completed_steps/)
      assert.match(code.node, /run\.snapshot.*step\.thinking.*step\.delta/s)
    }
  }
  const { node } = exampleCode(base, 'run', params)
  const ids = { run_id: '12', conversation_id: '34' }
  const start = { type: 'run.started', run_id: '12', data: { ...ids, include_steps: true } }
  const source = { position: 0, role_name: '助手', node_id: 'coordinator', is_main_role: true, kind: 'agent.turn' }
  const step = { ...source, status: 'running', is_role_result: false }
  const snapshot = { type: 'run.snapshot', run_id: '12', data: { ...start.data, origin: 'api', revision: 1, status: 'running', steps: [step] } }
  const thought = { type: 'step.thinking', run_id: '12', data: { ...source, text: '核对' } }
  const delta = { type: 'step.delta', run_id: '12', data: { ...source, text: '草稿' } }
  const final = { ...source, text: '复核结果', is_role_result: true, status: 'succeeded' }
  const committed = { ...snapshot, data: { ...snapshot.data, revision: 2, steps: [final] } }
  const completion = { type: 'step.completed', run_id: '12', data: final }
  const done = { type: 'run.completed', run_id: '12', data: { ...ids, status: 'succeeded', answer: '正式结果' } }
  const log: string[] = []
  const reply = await runStreamExample(node, eventStream([start, snapshot, thought, delta, snapshot, delta, committed, completion, done], true), log)
  assert.equal(reply.preview, '')
  assert.equal(reply.answer, '正式结果')
  const steps = log.map(line => JSON.parse(line))
  assert.deepEqual(steps[2], { ...step, thinking: '核对', text: '草稿' })
  assert.deepEqual(steps[4], { ...step, text: '草稿' })
  assert.deepEqual(steps.slice(5), [final])
  assert.deepEqual(reply.body, { query: params.query })
  await assert.rejects(runStreamExample(node, eventStream([start, thought, done])), /步骤增量不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, snapshot, { ...delta, run_id: '789' }, done])), /运行 ID 不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, snapshot, { ...delta,
    data: { ...delta.data, node_id: 'root' } }, done])), /步骤增量不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, committed, { ...completion,
    data: { ...final, node_id: 'root' } }, done])), /步骤结果不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, snapshot, { ...delta,
    data: { ...delta.data, is_main_role: false } }, done])), /步骤增量不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, committed, { ...completion,
    data: { ...final, is_main_role: false } }, done])), /步骤结果不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, { ...snapshot,
    data: { ...snapshot.data, steps: [{ ...step, is_main_role: 'true' }] } }, done])), /步骤格式错误/)
  const flow = { ...step, node_id: 'audit', kind: 'workflow', status: 'succeeded' }
  const workflow = { ...snapshot, data: { ...snapshot.data, steps: [{ ...flow, text: '内部输入', thinking: '内部返回值' }] } }
  const flowLog: string[] = []
  await runStreamExample(node, eventStream([start, workflow, { ...completion, data: flow }, done]), flowLog)
  assert.deepEqual(flowLog.map(line => JSON.parse(line)), [flow])
  await assert.rejects(runStreamExample(node, eventStream([start, workflow, { ...completion,
    data: { ...flow, node_id: source.node_id } }, done])), /步骤结果不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, { ...snapshot,
    data: { ...snapshot.data, steps: [{ ...flow, is_role_result: true, text: '内部输入' }] } }, done])), /步骤格式错误/)
  await assert.rejects(runStreamExample(node, eventStream([start, snapshot, delta])), /响应流中断/)
  const json = Response.json({ status: 0, data: { ...done.data, include_steps: true, steps: [{ ...step, status: 'succeeded', text: '过程' }] } })
  const transcript: string[] = []
  const sync = await runStreamExample(node, json, transcript)
  assert.equal(sync.answer, '正式结果')
  assert.equal(JSON.parse(transcript[0]).text, '过程')
})
