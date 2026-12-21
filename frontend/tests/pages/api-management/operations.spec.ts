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

test('按 Key 的权限筛选，工作流重新发布后仍可回查旧异步记录，失效或下架时不扩大授权', () => {
  const available = (key?: ApiKey) => operationsFor(apps, key).map(op => op.id)
  assert.deepEqual(available(), ['run', 'list', 'result'])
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

function eventStream(events: unknown[]) {
  const text = events.map(event => 'data: ' + JSON.stringify(event) + '\r\n\r\n').join('')
  const bytes = new TextEncoder().encode(': keepalive\n\n' + text)
  return new Response(new ReadableStream({
    start(controller) {
      for (const byte of bytes) controller.enqueue(Uint8Array.of(byte))
      controller.close()
    },
  }), { headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
}

async function runStreamExample(node: string, response: Response) {
  let preview = ''
  let answer = ''
  let conversationId = ''
  let request = ''
  await runInNewContext('(async () => {\n' + node + '\n})()', {
    TextDecoderStream,
    console: { log: (label: string, value: string) => {
      if (label.includes('会话 ID')) conversationId = value
      else answer = value
    } },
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
    assert.doesNotMatch(nonStreaming.curl, / -N /)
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

test('Node.js 流式示例拒绝失败事件、运行 ID 不匹配、提前断流和 HTTP 错误', async () => {
  const { node } = exampleCode(base, 'run', paramsForAgent({ ...apps[1], stream: true }))
  const start = { type: 'run.started', data: { run_id: '123' } }
  const preview = { type: 'message.delta', data: { text: '部分回答' } }
  const failure = { type: 'run.failed', data: { run_id: '123', status: 'failed', error_code: 'run_error' } }
  const mismatch = { type: 'run.completed', data: { run_id: '456', status: 'succeeded', answer: '其他运行' } }
  await assert.rejects(runStreamExample(node, eventStream([start, preview, failure])), /run_error/)
  await assert.rejects(runStreamExample(node, eventStream([start, preview, mismatch])), /运行 ID 不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([
    { type: 'run.started', data: { run_id: '123', conversation_id: '456' } },
    { type: 'run.completed', data: { run_id: '123', conversation_id: '789', status: 'succeeded', answer: '其他会话' } },
  ])), /会话 ID 不匹配/)
  await assert.rejects(runStreamExample(node, eventStream([start, preview])), /响应流中断/)
  const error = Response.json({ status: 1, message: '无权限' }, { status: 403 })
  await assert.rejects(runStreamExample(node, error), /无权限/)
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
          return Response.json({ status: 0, data: { run_id: runId, conversation_id: conversationId, status } }, { status: 202 })
        }
        assert.equal(target, url + '/' + runId)
        assert.equal(init.method ?? 'GET', 'GET')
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
