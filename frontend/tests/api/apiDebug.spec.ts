import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import {
  debugDraftError, debugAttachmentError, debugInputError, debugKeyError, debugPreviewParams, debugRequest,
  DebugUploadExpired, needsDebugUpload, prepareDebugRun, sendDebug, submittedDebugDraft,
  type DebugDraft, type DebugParams, type DebugResponse,
} from '@/api/apiDebug'
import type { WorkflowInputField } from '@/api/apiManagement'

const base = 'https://gateway.example.com:8443/gw/api/v1/external'
const key = 'flq_' + 'test-'.repeat(8) + '_01'
const signal = new AbortController().signal
const params: DebugParams = {
  appId: '1700000000000000001',
  query: '  请整理这段话。\n  ',
  conversationId: '9223372036854775807',
  requestId: '笔记-01',
  runId: '1700000000000000002',
}
const runPath = '/agents/' + params.appId + '/runs'

test('统一运行接口按模式构造请求，保留长 ID 和原文，省略无关或空字段', () => {
  const { query, runId, conversationId, requestId } = params
  assert.deepEqual(debugRequest('list', params), { method: 'GET', path: '/agents' })
  assert.deepEqual(debugRequest('result', params), { method: 'GET', path: runPath + '/' + runId })
  const blank = { ...params, appId: '', requestId: '', conversationId: ' ', runId: '' }
  assert.equal(debugRequest('result', blank).path, '/agents/{app_id}/runs/{run_id}')
  for (const mode of ['workflow', 'harness'] as const) {
    const draft = { ...params, mode, stream: true, conversationId: ' ' + conversationId + ' ' }
    assert.deepEqual(debugRequest('run', draft), {
      method: 'POST', path: runPath, body: { query, conversation_id: conversationId, request_id: requestId },
    })
    assert.deepEqual(debugRequest('run', { ...draft, requestId: '' }).body, { query, conversation_id: conversationId })
    assert.deepEqual(debugRequest('run', { ...draft, conversationId: '' }).body, { query, request_id: requestId })
    assert.deepEqual(debugRequest('run', { ...blank, mode, stream: true }).body, { query })
    assert.deepEqual(debugRequest('run', { ...blank, mode, stream: false, async: true }).body, { query })
  }
})

test('工作流示例和调试请求发送相同的嵌套输入，保留空字符串、零、false 和 JSON 内的 null', async t => {
  const draft: DebugParams = {
    ...params,
    inputFields: [
      { name: 'customer', type: 'string', required: true },
      { name: 'memo', type: 'string', required: false, has_default: true },
      { name: 'amount', type: 'int', required: true },
      { name: 'ratio', type: 'float', required: true },
      { name: 'trial', type: 'bool', required: true },
      { name: 'items', type: 'array', required: false },
      { name: 'options', type: 'object', required: false },
      { name: 'request_id', type: 'string', required: false },
      { name: 'limit', type: 'int', required: false, has_default: true },
    ],
    inputs: {
      customer: '  中文  ', memo: '', amount: '0', ratio: '-1.25e2', trial: 'false',
      items: '[0, false, null, {"id":"01"}]', options: '{"colors":["red"],"optional":null}', limit: ' ', request_id: '订单 42',
    },
  }
  const expected = {
    query: params.query, conversation_id: params.conversationId, request_id: params.requestId,
    inputs: {
      customer: '  中文  ', memo: '', amount: 0, ratio: -125, trial: false,
      items: [0, false, null, { id: '01' }], options: { colors: ['red'], optional: null }, request_id: '订单 42',
    },
  }
  assert.equal(debugInputError('run', draft), '')
  assert.deepEqual(debugRequest('run', draft).body, expected)
  let sent: unknown
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    sent = JSON.parse(String(init.body))
    return Response.json({ status: 0, data: {
      status: 'succeeded', run_id: 'workflow-run', conversation_id: params.conversationId, answer: '完成',
    } })
  })
  await sendDebug(base, 'run', draft, key, signal)
  assert.deepEqual(sent, expected)
  assert.deepEqual(debugRequest('run', { ...draft, mode: 'harness' }), debugRequest('run', { ...params, mode: 'harness' }))
  for (const endpoint of ['result', 'list'] as const) {
    assert.deepEqual(debugRequest(endpoint, draft), debugRequest(endpoint, params))
  }
})

test('非法工作流输入按字段报错且不会发送，编辑过程中仍能渲染请求示例', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({}))
  const invalid = {
    string: ['a\0b'],
    int: ['1.5', '01', '"5"', '9007199254740992', 'null'],
    float: ['1e400', 'true', 'NaN', 'null'],
    bool: ['False', '0', '"true"'],
    array: ['[', '{}', 'null', '[1,]'],
    object: ['{', '[]', 'null', '"text"'],
  }
  for (const type of Object.keys(invalid) as (keyof typeof invalid)[]) {
    for (const value of invalid[type]) {
      const draft = { ...params, inputFields: [{ name: 'cost', type, required: false }], inputs: { cost: value } }
      assert.match(debugInputError('run', draft), /cost/)
      assert.equal(debugRequest('run', draft).body?.inputs, undefined)
      await assert.rejects(sendDebug(base, 'run', draft, key, signal), /cost/)
    }
  }
  assert.equal(fetch.mock.callCount(), 0)
})

test('嵌套 JSON 拒绝溢出和不安全整数，超长 ID 可作为字符串原样发送', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({}))
  for (const type of ['array', 'object'] as const) {
    const wrap = (value: string) => type === 'array' ? '[{"id":' + value + '}]' : '{"ids":[' + value + ']}'
    const inputFields = [{ name: 'orders', type, required: false }]
    for (const bad of ['1e400', '-1e400', '9007199254740993', '-9007199254740993']) {
      const draft = { ...params, inputFields, inputs: { orders: wrap(bad) } }
      assert.match(debugInputError('run', draft), /orders.*ID.*字符串/)
      assert.equal(debugRequest('run', draft).body?.inputs, undefined)
      await assert.rejects(sendDebug(base, 'run', draft, key, signal), /orders/)
    }
    const orders = wrap('["9007199254740993",9007199254740991,-9007199254740991,0.5,null]')
    const valid = { ...params, inputFields, inputs: { orders } }
    assert.equal(debugInputError('run', valid), '')
    assert.equal(JSON.stringify(debugRequest('run', valid).body?.inputs?.orders), orders)
  }
  assert.equal(fetch.mock.callCount(), 0)
})

test('只接受当前发布声明的自有字段，区分缺省、显式空值和必填并禁止覆盖内置输入', () => {
  const field: WorkflowInputField = { name: 'locale', type: 'string', required: true, has_default: true }
  const draft = { ...params, inputFields: [field] }
  assert.match(debugInputError('run', draft), /locale/)
  assert.equal(debugInputError('run', { ...draft, inputs: { locale: '' } }), '')
  assert.match(debugInputError('run', { ...draft, inputs: { locale: 'x'.repeat(131072) } }), /128 KiB/)
  assert.match(debugInputError('run', { ...draft, inputFields: [{ ...field, type: 'int' }], inputs: { locale: ' ' } }), /locale/)
  assert.match(debugInputError('run', { ...draft, inputFields: [field, field], inputs: { locale: 'zh' } }), /locale/)
  for (const name of ['text', 'conversation_id', 'undeclared']) {
    const input = { ...params, inputs: { [name]: 'unexpected' } }
    assert.ok(debugInputError('run', input).includes(name))
    assert.equal(debugRequest('run', input).body?.inputs, undefined)
    if (name !== 'undeclared') {
      assert.ok(debugInputError('run', { ...input, inputFields: [{ ...field, name }] }).includes(name))
    }
  }
  for (const name of ['constructor', '__proto__', 'toString']) {
    const input = { ...params, inputFields: [{ ...field, name }] }
    assert.ok(debugInputError('run', { ...input, inputs: {} }).includes(name))
    const inherited = Object.create({ [name]: 'inherited' })
    assert.equal(debugRequest('run', { ...input, inputs: inherited }).body?.inputs, undefined)
    const own = { [name]: 'explicit' }
    assert.deepEqual(debugRequest('run', { ...input, inputs: own }).body?.inputs, own)
  }
})

test('发送前校验 Key、正整数 ID、UTF-8 字节数和 JSON 上限', () => {
  assert.equal(debugKeyError('  ' + key + '\n'), '')
  for (const badKey of ['', 'Bearer ' + key, key.slice(1), key + 'x', key.replace('-', '.'), 'flq_test••••_01']) {
    assert.match(debugKeyError(badKey), /API Key/)
  }
  assert.equal(debugInputError('list', { ...params, query: '', appId: '' }), '')
  assert.equal(debugInputError('result', { ...params, query: '' }), '')
  assert.equal(debugInputError('run', params), '')
  for (const badID of ['0', '01', '+1', '3.14', '1/..', '9223372036854775808']) {
    assert.match(debugInputError('run', { ...params, appId: badID }), /智能体/)
    assert.match(debugInputError('run', { ...params, conversationId: badID }), /conversation_id/)
    assert.match(debugInputError('run', { ...params, mode: 'harness', conversationId: badID }), /conversation_id/)
    assert.match(debugInputError('result', { ...params, runId: badID }), /run_id/)
  }
  const query = '🚀'.repeat(8192)
  assert.equal(debugInputError('run', { ...params, query }), '')
  for (const invalid of [query + 'a', ' \n', 'a\0b']) {
    assert.match(debugInputError('run', { ...params, query: invalid }), /query/)
  }
  assert.match(debugInputError('run', { ...params, query: '\x01'.repeat(32000) }), /128 KiB/)
})

test('工作流与 Harness 原样保留请求标识，仅省略空串，首尾空白、NUL 或超过 128 字节均不发请求', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({}))
  const max = '🚀'.repeat(32)
  for (const mode of ['workflow', 'harness'] as const) {
    for (const requestId of ['', 'a', '工单 001', max]) {
      const draft = { ...params, mode, requestId }
      assert.equal(debugInputError('run', draft), '')
      assert.equal(debugRequest('run', draft).body?.request_id, requestId || undefined)
    }
    for (const requestId of [' ', ' retry', 'retry ', '\t请求', '请求\n', '\u0085x', 'x\u3000', 'x\0y', max + 'a']) {
      const draft = { ...params, mode, requestId }
      assert.match(debugInputError('run', draft), /request_id/)
      await assert.rejects(sendDebug(base, 'run', draft, key, signal), /request_id/)
    }
  }
  assert.equal(fetch.mock.callCount(), 0)
})

test('独立 fetch 仅发送输入的 Bearer，拒绝 Cookie、缓存和跟随跳转', async t => {
  const data = {
    run_id: '60a14693-8ef6-4a0b-bb18-57a0d7fbed06', status: 'succeeded',
    conversation_id: params.conversationId, answer: '已整理',
  }
  const sent: { url: string; init: RequestInit }[] = []
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    sent.push({ url, init })
    return Response.json({ status: 0, data: init.method === 'POST' ? data : { agents: [] } })
  })
  const reply = await sendDebug(base, 'run', params, ' ' + key + ' ', signal)
  assert.equal(reply.outcome, 'success')
  assert.equal(reply.httpStatus, 200)
  assert.equal(reply.status, 'succeeded')
  assert.equal(reply.runId, data.run_id)
  assert.equal(reply.conversationId, data.conversation_id)
  assert.ok(reply.elapsedMs >= 0)
  assert.equal(reply.text, JSON.stringify({ status: 0, data }, null, 2))
  assert.equal((await sendDebug(base, 'list', params, key, signal)).outcome, 'success')
  assert.equal(sent[0].url, base + runPath)
  assert.equal(sent[0].init.method, 'POST')
  assert.deepEqual(JSON.parse(String(sent[0].init.body)), {
    query: params.query, conversation_id: params.conversationId, request_id: params.requestId,
  })
  assert.equal(sent[1].url, base + '/agents')
  assert.equal(sent[1].init.method, 'GET')
  assert.equal(sent[1].init.body, undefined)
  for (const { url, init } of sent) {
    assert.equal(init.signal, signal)
    assert.equal(init.credentials, 'omit')
    assert.equal(init.cache, 'no-store')
    assert.equal(init.redirect, 'error')
    assert.equal(init.referrerPolicy, 'no-referrer')
    assert.equal(url.includes(key), false)
    const headers = new Headers(init.headers)
    assert.equal(headers.get('Authorization'), 'Bearer ' + key)
    assert.equal(headers.get('Content-Type'), init.method === 'POST' ? 'application/json' : null)
    assert.equal(headers.has('Cookie'), false)
  }
})

test('不向非法地址发送密钥，传入无效参数或错误凭据时不发请求', async t => {
  const fetch = t.mock.method(globalThis, 'fetch', async () => Response.json({}))
  for (const url of ['', 'ftp://host/v1/external', '/v1/external', '//host/v1/external', 'https://user:pwd@host/v1/external',
    'https://gateway.example.com/v1/workspace', base + '?x=1', base + '#', base + '?', base + '#/v1/external']) {
    await assert.rejects(sendDebug(url, 'list', params, key, signal), /地址/)
  }
  await assert.rejects(sendDebug(base, 'result', { ...params, runId: '../..' }, key, signal), /run_id/)
  const invalidInputs: Record<string, string>[] = [{}, { topic: '不支持的输入' }]
  for (const inputs of invalidInputs) {
    const harness: DebugParams = { ...params, mode: 'harness', inputs }
    assert.equal(debugRequest('run', harness).body?.inputs, undefined)
    await assert.rejects(sendDebug(base, 'run', harness, key, signal), /inputs/)
  }
  await assert.rejects(sendDebug(base, 'list', params, '', signal), /API Key/)
  await assert.rejects(sendDebug(base, 'list', params, key, AbortSignal.abort(key)), { name: 'AbortError' })
  assert.equal(fetch.mock.callCount(), 0)
})

test('统一 POST 直接返回 Harness 最终结果，兼容独立 GET 运行状态查询', async t => {
  const data = { run_id: params.runId, conversation_id: params.conversationId, status: 'succeeded', answer: '最终结果' }
  const harness: DebugParams = { ...params, mode: 'harness', async: true }
  t.mock.method(globalThis, 'fetch', async () => Response.json({ status: 0, data }))
  const reply = await sendDebug(base, 'run', harness, key, signal)
  assert.equal(reply.stream, false)
  assert.equal(reply.outcome, 'success')
  assert.equal(reply.runId, params.runId)
  assert.equal(reply.conversationId, params.conversationId)
  data.answer = ''
  for (const status of ['queued', 'running', 'canceled', 'failed', 'needs_reconciliation', 'unknown', 'succeeded']) {
    data.status = status
    assert.equal((await sendDebug(base, 'run', harness, key, signal)).outcome, 'failed')
    const reply = await sendDebug(base, 'result', harness, key, signal)
    assert.equal(reply.conversationId, params.conversationId)
    assert.equal(reply.status, status)
    assert.equal(reply.outcome, ['queued', 'running'].includes(status) ? 'pending' : 'failed')
  }
  data.answer = '最终结果'
  assert.equal((await sendDebug(base, 'result', harness, key, signal)).outcome, 'success')
  data.run_id = '123'
  const mismatched = await sendDebug(base, 'result', harness, key, signal)
  assert.equal(mismatched.outcome, 'failed')
  assert.equal(mismatched.runId, undefined)
})

test('异步 POST 按实际 HTTP 202 识别受理，重放已完成的 Harness 仍须另行查询', async t => {
  let data: Record<string, string>
  const sent: RequestInit[] = []
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    sent.push(init)
    return Response.json({ status: 0, message: '', data }, { status: 202 })
  })
  for (const mode of ['workflow', 'harness'] as const) {
    const workflow = mode === 'workflow'
    // Catalog hints may be stale in either direction.
    const draft = { ...params, mode, async: false, stream: !workflow }
    const statuses = workflow ? ['queued', 'running'] : ['queued', 'running', 'succeeded', 'failed', 'canceled']
    for (const status of statuses) {
      data = { status, run_id: params.runId, conversation_id: params.conversationId }
      const reply = await sendDebug(base, 'run', draft, key, signal)
      assert.equal(reply.httpStatus, 202)
      assert.equal(reply.stream, false)
      assert.equal(reply.status, status)
      assert.equal(reply.outcome, 'pending')
      assert.equal(reply.runId, params.runId)
      assert.equal(reply.conversationId, params.conversationId)
      assert.deepEqual(JSON.parse(String(sent.at(-1)?.body)), {
        query: params.query, request_id: params.requestId, conversation_id: params.conversationId,
      })
    }
  }
  assert.equal(sent.length, 7)
})

test('缺少有效运行 ID、会话不匹配、含答案或业务失败的异步回执无法用于查询', async t => {
  let data: Record<string, unknown>
  let status = 0
  t.mock.method(globalThis, 'fetch', async () => Response.json({ status, data }, { status: 202 }))
  const receipt = { run_id: params.runId, status: 'queued', conversation_id: params.conversationId }
  const harness: DebugParams = { ...params, mode: 'harness', async: true }
  for (data of [
    { ...receipt, run_id: '0' }, { ...receipt, run_id: 'workflow-run' }, { ...receipt, run_id: 123 },
    { ...receipt, status: 'unknown' }, { ...receipt, status: 'succeeded', answer: '完成' },
    { ...receipt, conversation_id: '123' },
  ]) {
    const reply = await sendDebug(base, 'run', harness, key, signal)
    assert.equal(reply.outcome, 'failed')
    assert.equal(reply.runId, undefined)
  }
  for (data of [{ ...receipt, conversation_id: undefined }, { ...receipt, conversation_id: '0' }, { ...receipt, conversation_id: '123' }]) {
    assert.equal((await sendDebug(base, 'run', params, key, signal)).outcome, 'failed')
  }
  data = receipt
  assert.equal((await sendDebug(base, 'result', harness, key, signal)).outcome, 'failed')
  status = 1
  assert.equal((await sendDebug(base, 'run', harness, key, signal)).outcome, 'failed')
})

test('工作流 GET 校验运行 ID、返回历史会话，只有运行成功且存在完整回答才算成功', async t => {
  const draft: DebugParams = { ...params, mode: 'workflow', async: false }
  const ids = { run_id: params.runId, conversation_id: '1700000000000000003' }
  let data: Record<string, string>
  t.mock.method(globalThis, 'fetch', async () => Response.json({ status: 0, data }))
  for (const status of ['queued', 'running', 'failed', 'succeeded']) {
    data = { ...ids, status }
    if (status === 'failed') data.error_code = 'run_failed'
    if (status === 'succeeded') data.answer = '完整回答'
    const reply = await sendDebug(base, 'result', draft, key, signal)
    assert.equal(reply.status, status)
    assert.equal(reply.runId, params.runId)
    assert.equal(reply.conversationId, ids.conversation_id)
    assert.equal(reply.outcome, status === 'succeeded' ? 'success' : status === 'failed' ? 'failed' : 'pending')
    assert.deepEqual(JSON.parse(reply.text).data, data)
  }
  const complete = { status: 'succeeded', answer: '回答' }
  for (data of [
    { ...complete, run_id: params.runId }, { ...complete, ...ids, run_id: '1' },
    { ...complete, ...ids, conversation_id: '0' }, { ...complete, ...ids, answer: ' ' },
  ]) {
    assert.equal((await sendDebug(base, 'result', draft, key, signal)).outcome, 'failed')
  }
})

test('保留 HTTP 和业务错误正文，JSON 转义、纯文本和异常都不回显密钥', async t => {
  let httpStatus = 200
  let body = ''
  t.mock.method(globalThis, 'fetch', async () => {
    if (httpStatus === 0) throw new Error('网络失败 ' + key)
    return new Response(body, { status: httpStatus })
  })
  for (httpStatus of [401, 403, 500, 200]) {
    body = JSON.stringify({ status: httpStatus === 200 ? 1 : 0, message: '拒绝 ' + key, data: { agents: [] } })
      .replace('flq_', '\\u0066lq_')
    const reply = await sendDebug(base, 'list', params, key, signal)
    assert.equal(reply.outcome, 'failed')
    assert.equal(reply.httpStatus, httpStatus)
    assert.match(reply.text, /拒绝/)
    assert.ok(!JSON.stringify(reply).includes(key))
  }
  body = '代理响应 ' + key + ' ' + key
  const reply = await sendDebug(base, 'list', params, key, signal)
  assert.equal(reply.outcome, 'failed')
  assert.match(reply.text, /代理响应/)
  assert.ok(!reply.text.includes(key))
  httpStatus = 0
  await assert.rejects(sendDebug(base, 'list', params, key, signal), (error: Error) => !error.message.includes(key))
  const aborted = new AbortController()
  aborted.abort(key)
  await assert.rejects(sendDebug(base, 'list', params, key, aborted.signal), (error: Error) =>
    error.name === 'AbortError' && !error.message.includes(key))
})

const frame = (type: string, data: object) => 'data: ' + JSON.stringify({ type, data }) + '\r\n\r\n'

function sse(text: string, chunkSize = 256) {
  const bytes = new TextEncoder().encode(text)
  const body = new ReadableStream<Uint8Array>({
    start(controller) {
      for (let offset = 0; offset < bytes.length; offset += chunkSize) {
        controller.enqueue(bytes.subarray(offset, offset + chunkSize))
      }
      controller.close()
    },
  })
  return new Response(body, { headers: { 'Content-Type': 'text/event-stream; charset=utf-8' } })
}

test('同步 502、流式失败和运行记录分别展示 MCP 服务端错误，错误详情和响应正文均隐藏密钥', async t => {
  const draft: DebugParams = { ...params, mode: 'harness' }
  const ids = { run_id: params.runId, conversation_id: params.conversationId }
  const failed = {
    ...ids, status: 'failed', error_code: 'mcp_error', tool_name: 'lookup',
    error_message: '请求被拒绝\n' + key, mcp_http_status: 429, mcp_rpc_code: -32000,
  }
  const json = (data: object, status = 200) => Response.json({ status: status === 200 ? 0 : 1, data }, { status })
  const stream = (data: object) => sse(frame('run.started', ids) + frame('run.failed', data), 1)
  let response: Response
  t.mock.method(globalThis, 'fetch', async () => response)
  for (const [id, reply] of [['run', json(failed, 502)], ['run', stream(failed)], ['result', json(failed)]] as const) {
    response = reply
    const result = await sendDebug(base, id, draft, key, signal)
    assert.equal(result.outcome, 'failed')
    assert.equal(result.runId, ids.run_id)
    assert.equal(result.conversationId, ids.conversation_id)
    assert.deepEqual(result.mcpError, {
      message: '请求被拒绝\n[已隐藏 API Key]', toolName: 'lookup', httpStatus: 429, rpcCode: -32000,
    })
    assert.ok(!JSON.stringify(result).includes(key))
    assert.match(result.text, /请求被拒绝/)
  }
  response = json({ ...ids, status: 'failed', error_code: 'mcp_error' })
  assert.equal((await sendDebug(base, 'result', draft, key, signal)).mcpError, undefined)
  response = json({ ...failed, error_message: { private: 'unexpected' } })
  assert.equal((await sendDebug(base, 'result', draft, key, signal)).mcpError, undefined)
  response = json({ ...failed, error_code: 'mcp_unavailable' })
  assert.equal((await sendDebug(base, 'result', draft, key, signal)).mcpError?.httpStatus, 429)
  response = json({ ...failed, status: 'needs_reconciliation', error_code: 'write_unconfirmed',
    mcp_http_status: null, mcp_rpc_code: 0, tool_name: key })
  const write = await sendDebug(base, 'result', draft, key, signal)
  assert.equal(write.status, 'needs_reconciliation')
  assert.equal(write.mcpError?.rpcCode, 0)
  assert.equal(write.mcpError?.httpStatus, undefined)
  assert.ok(!JSON.stringify(write).includes(key))

  for (response of [
    json({ ...failed, conversation_id: '5' }, 502), stream({ ...failed, run_id: '42' }),
    stream({ ...failed, conversation_id: '5' }), json({ ...failed, status: 'succeeded', answer: 'unexpected' }, 502),
  ]) {
    const result = await sendDebug(base, 'run', draft, key, signal)
    assert.equal(result.outcome, 'failed')
    assert.equal(result.mcpError, undefined)
  }
  response = json({ ...failed, run_id: '42' })
  assert.equal((await sendDebug(base, 'result', draft, key, signal)).mcpError, undefined)
})

test('Harness 待审批时保留运行和会话 ID，支持 202、SSE 及查询，不提交第二次请求', async t => {
  const input: DebugParams = { ...params, mode: 'harness' }
  const ids = { run_id: params.runId, conversation_id: params.conversationId }
  const item = { approval_id: '9223372036854775807', revision: 2, policy: 'confirm', can_approve: true, effect: 'write',
    tool_name: 'save', argument_keys: ['name'], expires_at: 2000000000 }
  const approvals = [item, { ...item, approval_id: '42', policy: 'admin', can_approve: false }]
  const waiting = { ...ids, status: 'waiting_approval', approvals }
  const json = (status: number, data: object) => Response.json({ status: 0, data }, { status })
  const streamed = (data: object) => sse(frame('run.started', ids) + frame('run.waiting_approval', data), 1)
  let response: Response
  const fetch = t.mock.method(globalThis, 'fetch', async () => response)
  for (const method of ['json', 'stream', 'result'] as const) {
    const read = (data: object) => {
      response = method === 'stream' ? streamed(data) : json(method === 'result' ? 200 : 202, data)
      return sendDebug(base, method === 'result' ? 'result' : 'run', input, key, signal)
    }
    const calls = fetch.mock.callCount()
    const result = await read(waiting)
    assert.equal(fetch.mock.callCount(), calls + 1)
    assert.equal(result.outcome, 'pending')
    assert.equal(result.status, 'waiting_approval')
    assert.equal(result.runId, ids.run_id)
    assert.equal(result.conversationId, ids.conversation_id)
    assert.equal(result.stream, method === 'stream')
    assert.deepEqual(result.approvals, approvals)
    const hidden = await read({ ...ids, status: 'waiting_approval' })
    assert.equal(hidden.outcome, 'pending')
    assert.equal(hidden.approvals, undefined)
    for (const items of [[item, item], [{ ...item, policy: 'admin' }], [{ ...item, tool_name: key }], [null]]) {
      const failed = await read({ ...waiting, approvals: items })
      assert.equal(failed.outcome, 'failed')
      assert.equal(failed.approvals, undefined)
      assert.ok(!failed.text.includes(key))
    }
    for (const invalid of [{ conversation_id: '123' }, { run_id: 'abc' }, { answer: '意外的正文' }, { error_code: 'run_failed' }]) {
      assert.equal((await read({ ...waiting, ...invalid })).outcome, 'failed')
    }
  }
  for (response of [json(200, waiting), streamed({ ...waiting, run_id: '456' }), streamed({ ...ids, status: 'running' })]) {
    assert.equal((await sendDebug(base, 'run', input, key, signal)).outcome, 'failed')
  }
})

test('工作流按实际响应读取 SSE，跨 UTF-8 和增量分片隐藏密钥，只用终态确认成功', async t => {
  const ids = { run_id: 'workflow-run', conversation_id: params.conversationId }
  const final = { ...ids, status: 'succeeded', answer: '已完成 ' + key }
  const stream = frame('run.started', ids) + ': keep-alive\r\n\r\n' +
    frame('message.delta', { text: '中文' + key.slice(0, 2) }) +
    frame('message.delta', { text: key.slice(2, 40) }) +
    frame('message.delta', { text: key.slice(40) + '。' }) + frame('run.completed', final)
  const updates: DebugResponse[] = []
  t.mock.method(globalThis, 'fetch', async () => sse(stream, 1))
  const reply = await sendDebug(base, 'run', { ...params, stream: false, async: true }, key, signal, event => updates.push(event))
  assert.deepEqual(updates.map(update => update.text), ['', '中文', '中文', '中文[已隐藏 API Key]。'])
  assert.ok(updates.every(update => update.outcome === 'pending' && update.stream && update.runId === ids.run_id &&
    update.conversationId === ids.conversation_id))
  assert.equal(reply.stream, true)
  assert.equal(reply.outcome, 'success')
  assert.equal(reply.answer, '已完成 [已隐藏 API Key]')
  assert.doesNotMatch(reply.events!, new RegExp(key.slice(2, 40)))
  const frames = reply.events!.trim().split('\n\n').map(line => JSON.parse(line.slice('data: '.length)))
  assert.equal(frames[0].type, 'run.started')
  assert.equal(frames.slice(1, -1).map(frame => frame.data.text).join(''), '中文' + '*'.repeat(key.length) + '。')
  assert.deepEqual(frames[frames.length - 1], JSON.parse(reply.text))
  assert.deepEqual(JSON.parse(reply.text), {
    type: 'run.completed', data: { ...final, answer: '已完成 [已隐藏 API Key]' },
  })
  assert.ok(!JSON.stringify(reply).includes(key))
})

test('Harness 调试按运行 ID 显示已完成步骤，进度不替代预览或最终回答', async t => {
  const harness: DebugParams = { ...params, mode: 'harness', stream: false, runId: '' }
  const ids = { run_id: '901', conversation_id: params.conversationId }
  const started = frame('run.started', ids)
  const completed = frame('run.completed', { ...ids, status: 'succeeded', answer: '完整正文' })
  const progress = (completed_steps: unknown, run_id = ids.run_id) => frame('run.progress', { run_id, completed_steps })
  let stream = started + progress(2) + frame('message.delta', { text: '预览' }) + progress(9) + completed
  const headers: (string | null)[] = []
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    headers.push(new Headers(init.headers).get('accept'))
    return sse(stream, 4096)
  })
  const updates: DebugResponse[] = []
  const reply = await sendDebug(base, 'run', harness, key, signal, e => updates.push(e))
  assert.equal(headers[0], 'text/event-stream, application/json')
  assert.deepEqual(updates.map(e => [e.completedSteps, e.text]), [[undefined, ''], [2, ''], [2, '预览'], [9, '预览']])
  assert.ok(updates.every(e => e.outcome === 'pending' && e.answer === undefined))
  assert.equal(reply.answer, '完整正文')
  assert.match(reply.events!, /run\.progress/)
  const chunks = ['部分 f', 'lq', ' 正文以 f 结尾 f']
  stream = started + chunks.map(text => frame('message.delta', { text })).join('') + completed
  const trace = (await sendDebug(base, 'run', harness, key, signal)).events!
  assert.deepEqual(trace.trim().split('\n\n').slice(1, -1).map(line => JSON.parse(line.slice(6)).data.text), chunks)
  for (const invalid of [
    progress(0), progress(-1), progress(1.5), progress('2'), progress(Number.MAX_SAFE_INTEGER + 1),
    progress(2, '456'), frame('run.progress', { completed_steps: 2 }), progress(3) + progress(2),
    frame('unrecognized', ids),
  ]) {
    stream = started + invalid + completed
    const failed = await sendDebug(base, 'run', harness, key, signal)
    assert.equal(failed.interrupted, true)
    assert.equal(failed.answer, undefined)
  }
  stream = started + progress(1) + completed
  assert.equal((await sendDebug(base, 'run', { ...params, mode: 'workflow' }, key, signal)).outcome, 'failed')
  assert.equal(headers[headers.length - 1], null)
  stream = started + frame('message.delta', { text: 'a'.repeat(140000) }) + progress(5) + completed
  const clipped = await sendDebug(base, 'run', harness, key, signal)
  assert.match(clipped.events!, /中间事件已省略.*run\.completed/s)
  assert.doesNotMatch(clipped.events!, /a{100}|run\.progress/)
  assert.equal(clipped.answer, '完整正文')
})

test('Harness 流式和 JSON 共用请求参数，错误事件或非流式 403 不算成功', async t => {
  const harness: DebugParams = { ...params, mode: 'harness', stream: true }
  const ids = { run_id: params.runId, conversation_id: params.conversationId }
  const start = frame('run.started', ids)
  let response = sse(start + frame('run.completed', { ...ids, status: 'succeeded', answer: '完成' }))
  let request: unknown
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    request = JSON.parse(String(init.body))
    return response
  })
  const run = () => sendDebug(base, 'run', harness, key, signal)
  const done = await run()
  assert.equal(done.outcome, 'success')
  assert.equal(done.answer, '完成')
  assert.equal(done.runId, params.runId)
  assert.equal(done.conversationId, params.conversationId)
  assert.deepEqual(request, { query: params.query, request_id: params.requestId, conversation_id: params.conversationId })
  for (const type of ['run.failed', 'error']) {
    response = sse(start + frame(type, { ...ids, status: 'failed', error_code: 'invalid_model', message: key }))
    const failed = await run()
    assert.equal(failed.outcome, 'failed')
    assert.equal(failed.answer, undefined)
    assert.equal(failed.runId, ids.run_id)
    assert.match(failed.text, /invalid_model/)
    assert.ok(!failed.text.includes(key))
  }
  response = Response.json({ status: 1, message: '授权失败' }, { status: 403 })
  const denied = await run()
  assert.equal(denied.outcome, 'failed')
  assert.equal(denied.stream, false)
  assert.equal(denied.httpStatus, 403)
  assert.match(denied.text, /授权失败/)
})

test('Harness 首次调用保留服务端分配的会话，续聊与查询都需核对 ID，旧记录仅在未指定会话时可读', async t => {
  const first: DebugParams = { ...params, mode: 'harness', conversationId: '' }
  const followUp: DebugParams = { ...first, conversationId: params.conversationId }
  let response: Response
  t.mock.method(globalThis, 'fetch', async () => response)
  for (const kind of ['sync', 'async', 'stream', 'result'] as const) {
    const endpoint = kind === 'result' ? 'result' : 'run'
    async function read(draft: DebugParams, conversationId: unknown) {
      const ids = { run_id: params.runId, conversation_id: conversationId }
      const data = { ...ids, status: 'succeeded', answer: '完成' }
      if (kind === 'stream') {
        response = sse(frame('run.started', ids) + frame('run.completed', data))
      } else if (kind === 'async') {
        response = Response.json({ status: 0, data: { ...ids, status: 'queued' } }, { status: 202 })
      } else {
        response = Response.json({ status: 0, data })
      }
      return sendDebug(base, endpoint, draft, key, signal)
    }
    const expected = kind === 'async' ? 'pending' : 'success'
    const assigned = await read(first, params.conversationId)
    assert.equal(assigned.outcome, expected, kind)
    assert.equal(assigned.conversationId, params.conversationId)
    const legacy = await read(first, undefined)
    assert.equal(legacy.outcome, expected, kind)
    assert.equal(legacy.conversationId, undefined)
    for (const invalid of [0, 123, null, '', '0', '001', '9223372036854775808']) {
      assert.equal((await read(first, invalid)).outcome, 'failed', kind)
    }
    for (const mismatch of [undefined, '123']) {
      const reply = await read(followUp, mismatch)
      assert.equal(reply.outcome, 'failed', kind)
      assert.equal(reply.conversationId, undefined)
    }
  }
})

test('Harness SSE 开始时回传会话 ID，最终事件缺失或替换该 ID 时不能认定成功', async t => {
  const harness: DebugParams = { ...params, mode: 'harness', conversationId: '' }
  const ids = { run_id: params.runId, conversation_id: params.conversationId }
  const start = frame('run.started', ids) + frame('message.delta', { text: '部分回答' })
  let response: Response
  t.mock.method(globalThis, 'fetch', async () => response)
  for (const conversation_id of [undefined, '123']) {
    const updates: DebugResponse[] = []
    response = sse(start + frame('run.completed', { ...ids, conversation_id, status: 'succeeded', answer: '完成' }))
    const result = await sendDebug(base, 'run', harness, key, signal, event => updates.push(event))
    assert.deepEqual(updates.map(event => event.conversationId), [params.conversationId, params.conversationId])
    assert.equal(result.outcome, 'failed')
  }
})

test('缺失、损坏或身份不匹配的 SSE 不能把已输出内容标记为成功，取消后停止回调', async t => {
  const ids = { run_id: 'workflow-run', conversation_id: params.conversationId }
  const start = frame('run.started', ids) + frame('message.delta', { text: '部分回答' })
  const final = { ...ids, status: 'succeeded', answer: '完成' }
  const done = frame('run.completed', final)
  let source = ''
  t.mock.method(globalThis, 'fetch', async () => sse(source))
  for (source of [
    '', start, done, start + start + done, start + 'data: {\n\n', start + done.slice(0, -5),
    frame('run.started', { ...ids, conversation_id: '33' }) + frame('run.completed', { ...final, conversation_id: '33' }),
    start + frame('run.completed', { ...final, run_id: 'other' }),
    start + frame('run.completed', { ...final, conversation_id: '33' }),
    start + frame('run.completed', { ...final, answer: '' }),
    start + frame('run.completed', { ...final, status: 'failed' }),
  ]) {
    const result = await sendDebug(base, 'run', params, key, signal)
    assert.equal(result.stream, true)
    assert.equal(result.outcome, 'failed')
    assert.equal(result.answer, undefined)
  }
  source = start + done
  const controller = new AbortController()
  let updates = 0
  await assert.rejects(sendDebug(base, 'run', params, key, controller.signal, () => {
    updates++
    controller.abort(key)
  }), (error: Error) => error.name === 'AbortError' && !error.message.includes(key))
  assert.equal(updates, 1)
})

test('提交 MCP 审批只发送一次 POST，校验原运行和指定审批的回执', async t => {
  const draft: DebugParams = { ...params, mode: 'harness', approvalId: '9223372036854775807', revision: '2',
    commandId: 'review-21', decision: 'approve' }
  const path = runPath + '/' + draft.runId + '/approvals'
  const body = { command_id: draft.commandId, expected_revision: 2, decision: 'approve' }
  assert.deepEqual(debugRequest('decide', draft), { method: 'POST', path: path + '/' + draft.approvalId, body })
  const receipt = { run_id: draft.runId, approval_id: draft.approvalId, status: 'approved' }
  let data: unknown
  const fetch = t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    assert.equal(url, base + path + '/' + draft.approvalId)
    assert.equal(init.method, 'POST')
    assert.equal(init.credentials, 'omit')
    assert.deepEqual(JSON.parse(String(init.body)), body)
    return Response.json({ status: 0, data })
  })
  for (const invalid of [{ mode: 'workflow' }, { runId: '' }, { revision: '0' }, { revision: '1e2' },
    { commandId: '' }, { commandId: ' command' }, { approvalId: '9223372036854775808' }, { decision: undefined }]) {
    await assert.rejects(sendDebug(base, 'decide', { ...draft, ...invalid } as DebugParams, key, signal))
  }
  assert.equal(fetch.mock.callCount(), 0)
  for (const change of [{ approval_id: '1' }, { run_id: '1' }, { status: 'rejected' }, { status: 'succeeded' }, {}]) {
    data = { ...receipt, ...change }
    const result = await sendDebug(base, 'decide', draft, key, signal)
    assert.equal(result.outcome, Object.keys(change).length ? 'failed' : 'success')
    assert.equal(result.conversationId, undefined)
  }
  assert.equal(fetch.mock.callCount(), 5)
})

test('批准后同一次 POST 接收原任务 SSE，再次审批、增量和最终回答均使用原运行与会话', async t => {
  const input: DebugParams = { ...params, mode: 'harness', stream: false, requestId: '',
    approvalId: '12', revision: '1', commandId: 'first', decision: 'approve' }
  const ids = { run_id: input.runId, conversation_id: input.conversationId }
  const item = { approval_id: '13', revision: 3, policy: 'confirm', can_approve: true, effect: 'read',
    tool_name: 'lookup', argument_keys: ['name'], expires_at: 2000000000 }
  const start = frame('run.started', ids)
  const waiting = { ...ids, status: 'waiting_approval', approvals: [item] }
  const requests: { url: string; init: RequestInit }[] = []
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    requests.push({ url, init })
    return requests.length === 1 ? sse(start + frame('run.waiting_approval', waiting), 1)
      : sse(start + frame('message.delta', { text: '后续' + key.slice(0, 18) }) +
        frame('message.delta', { text: key.slice(18) + '回答' }) +
        frame('run.completed', { ...ids, status: 'succeeded', answer: '最终回答 ' + key }), 1)
  })
  const first = await sendDebug(base, 'decide', input, key, signal)
  assert.equal(requests.length, 1)
  assert.equal(first.outcome, 'pending')
  assert.equal(first.status, 'waiting_approval')
  assert.deepEqual(first.approvals, [item])
  assert.equal(first.conversationId, ids.conversation_id)
  const updates: DebugResponse[] = []
  const second = await sendDebug(base, 'decide', {
    ...input, approvalId: item.approval_id, revision: String(item.revision), commandId: 'second',
  }, key, signal, x => updates.push(x))
  assert.equal(requests.length, 2)
  for (const [index, { url, init }] of requests.entries()) {
    assert.equal(url, base + runPath + '/' + input.runId + '/approvals/' + (index ? '13' : '12'))
    assert.equal(init.method, 'POST')
    assert.equal(new Headers(init.headers).get('accept'), 'text/event-stream, application/json')
    assert.deepEqual(JSON.parse(String(init.body)), {
      decision: 'approve', command_id: index ? 'second' : 'first', expected_revision: index ? 3 : 1,
    })
  }
  assert.deepEqual(updates.map(x => x.text), ['', '后续', '后续[已隐藏 API Key]回答'])
  assert.equal(second.outcome, 'success')
  assert.equal(second.status, 'succeeded')
  assert.equal(second.runId, ids.run_id)
  assert.equal(second.conversationId, ids.conversation_id)
  assert.equal(second.stream, true)
  assert.equal(second.answer, '最终回答 [已隐藏 API Key]')
  assert.match(second.text, /最终回答/)
  assert.ok(!JSON.stringify(second).includes(key))
})

test('GET 恢复 SSE 仅按显式选择发送 Accept，非流式任务和拒绝审批保持 JSON 回执', async t => {
  const input: DebugParams = { ...params, mode: 'harness', approvalId: '13', revision: '2', commandId: 'review-1' }
  const ids = { run_id: input.runId, conversation_id: input.conversationId }
  const answer = { ...ids, status: 'succeeded', answer: '回答' }
  const headers: (string | null)[] = []
  let response: Response
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    headers.push(new Headers(init.headers).get('accept'))
    if (init.method === 'GET') {
      assert.equal(init.body, undefined)
      assert.equal(url, base + runPath + '/' + input.runId)
    }
    return response
  })
  const stream = () => sse(frame('run.started', ids) + frame('run.completed', answer))
  response = Response.json({ status: 0, data: answer })
  assert.equal((await sendDebug(base, 'result', input, key, signal)).outcome, 'success')
  response = stream()
  const resumed = await sendDebug(base, 'result', { ...input, resumeStream: true }, key, signal)
  assert.equal(resumed.outcome, 'success')
  assert.equal(resumed.stream, true)
  assert.equal(resumed.answer, answer.answer)
  response = Response.json({ status: 0, data: answer })
  assert.equal((await sendDebug(base, 'result', { ...input, resumeStream: true }, key, signal)).stream, false)
  for (const decision of ['reject', 'approve'] as const) {
    const status = decision === 'reject' ? 'rejected' : 'approved'
    response = Response.json({ status: 0, data: { run_id: input.runId, approval_id: input.approvalId, status } })
    const receipt = await sendDebug(base, 'decide', { ...input, decision }, key, signal)
    assert.equal(receipt.status, status)
    assert.equal(receipt.stream, false)
  }
  response = stream()
  assert.equal((await sendDebug(base, 'decide', { ...input, decision: 'reject' }, key, signal)).outcome, 'failed')
  const accept = 'text/event-stream, application/json'
  assert.deepEqual(headers, [null, accept, accept, null, accept, null])
})

test('审批续流与恢复 SSE 校验原运行、会话及结束事件，失败和断开都不自动重试', async t => {
  const ids = { run_id: params.runId, conversation_id: params.conversationId }
  const start = frame('run.started', ids)
  const complete = { ...ids, status: 'succeeded', answer: '已完成' }
  let source: string
  const calls = t.mock.method(globalThis, 'fetch', async () => sse(source, 2))
  for (const endpoint of ['decide', 'result'] as const) {
    const input: DebugParams = { ...params, mode: 'harness', resumeStream: endpoint === 'result',
      approvalId: '23', revision: '1', commandId: 'review', decision: 'approve' }
    for (source of [
      frame('run.started', { ...ids, run_id: '456' }) + frame('run.completed', { ...complete, run_id: '456' }),
      frame('run.started', { ...ids, conversation_id: '123' }) + frame('run.completed', { ...complete, conversation_id: '123' }),
      start + frame('run.completed', { ...complete, run_id: '42' }),
      start + frame('run.completed', { ...complete, conversation_id: '42' }),
      start + frame('message.delta', { text: '尚未结束' }),
    ]) {
      const before = calls.mock.callCount()
      const result = await sendDebug(base, endpoint, input, key, signal)
      assert.equal(result.outcome, 'failed')
      assert.equal(result.interrupted, true)
      assert.equal(calls.mock.callCount(), before + 1)
      assert.doesNotMatch(result.text, /已完成/)
    }
    source = start + frame('run.failed', { ...ids, status: 'failed', error_code: 'mcp_error', error_message: '连接失败' })
    const failure = await sendDebug(base, endpoint, input, key, signal)
    assert.equal(failure.outcome, 'failed')
    assert.equal(failure.interrupted, undefined)
    assert.equal(failure.mcpError?.message, '连接失败')
    const controller = new AbortController()
    const before = calls.mock.callCount()
    await assert.rejects(sendDebug(base, endpoint, input, key, controller.signal, () => controller.abort(key)), { name: 'AbortError' })
    assert.equal(calls.mock.callCount(), before + 1)
  }
})

const harnessIds = { run_id: params.runId, conversation_id: params.conversationId }
const stepSource = { position: 0, kind: 'agent.turn', node_id: 'reviewer', role_name: '资料助手', is_main_role: false }
const runningStep = { ...stepSource, status: 'running', is_role_result: false }
const runningView = { ...harnessIds, include_steps: true, origin: 'api', revision: 2, status: 'running', steps: [runningStep] }
const event = (type: string, data: object, run_id = params.runId) => 'event: ' + type + '\ndata: ' + JSON.stringify({ type, run_id, data }) + '\n\n'
const startSteps = event('run.started', { ...harnessIds, include_steps: true })
const firstView = event('run.snapshot', runningView)
const finalAnswer = { ...harnessIds, status: 'succeeded', answer: '最终回答' }
const endSteps = event('run.completed', finalAnswer)

test('新发布 Harness 以原运行快照决定过程，调试、审批和恢复分别追加思考和正文，替换旧步骤且隐藏跨片密钥', async t => {
  const harness: DebugParams = { ...params, mode: 'harness', include_steps: false, resumeStream: true, decision: 'approve',
    approvalId: '12', commandId: 'once', revision: '1' }
  const delta = (type: string, text: string) => event(type, { ...stepSource, text })
  const completed = { ...stepSource, status: 'succeeded', text: '已提交', is_role_result: true }
  const final = { ...completed, thinking: '完成' }
  const stream = startSteps + firstView + delta('step.thinking', '先核对') + delta('step.delta', '草稿') +
    event('run.snapshot', { ...runningView, steps: [{ ...runningStep, text: '重置' + key.slice(0, 20) }] }) +
    delta('step.thinking', '思考' + key.slice(0, 30)) + delta('step.delta', key.slice(20)) +
    delta('step.thinking', key.slice(30)) + event('run.snapshot', { ...runningView, ...finalAnswer, revision: 3, steps: [final] }) +
    event('step.completed', { ...completed, assignment: '私有任务' }) + endSteps
  const calls: string[] = []
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    calls.push(init.method!)
    assert.equal(new Headers(init.headers).get('accept'), 'text/event-stream, application/json')
    assert.doesNotMatch(String(init.body), /include_steps|progress=steps/)
    return sse(stream, 11)
  })
  for (const endpoint of ['run', 'decide', 'result'] as const) {
    const updates: DebugResponse[] = []
    const result = await sendDebug(base, endpoint, harness, key, signal, step => updates.push(step))
    assert.equal(result.outcome, 'success')
    assert.ok(updates.every(e => e.text === '' && !e.answer && e.outcome === 'pending'))
    assert.deepEqual(updates[3].steps, [{ ...runningStep, thinking: '先核对', text: '草稿' }])
    assert.deepEqual(updates[4].steps, [{ ...runningStep, text: '重置' }])
    assert.deepEqual(updates[7].steps, [{ ...runningStep, text: '重置[已隐藏 API Key]', thinking: '思考[已隐藏 API Key]' }])
    assert.deepEqual(result.steps, [final])
    assert.equal(result.answer, finalAnswer.answer)
    assert.match(result.events!, /run\.snapshot.*step\.thinking.*step\.delta.*step\.completed.*run\.completed/s)
    const committed = result.events!.split('\n\n').find(block => block.startsWith('event: step.completed\n'))!
    assert.deepEqual(JSON.parse(committed.split('data: ')[1]).data, completed)
    assert.doesNotMatch(result.events!, /私有任务/)
    assert.ok(!JSON.stringify([result, updates]).includes(key.slice(0, 14)))
  }
  assert.deepEqual(calls, ['POST', 'POST', 'GET'])
})

test('缺失或错序、串运行、隐藏预览、非法步骤和提前断流不能成为有效的过程响应', async t => {
  const input: DebugParams = { ...params, mode: 'harness', include_steps: true }
  let stream = ''
  t.mock.method(globalThis, 'fetch', async () => sse(stream))
  const delta = event('step.delta', { ...stepSource, text: '内容' })
  const completed = { ...runningStep, status: 'succeeded', is_role_result: true, text: '内容' }
  const completedView = event('run.snapshot', { ...runningView, steps: [completed] })
  const disabled = event('run.started', { ...harnessIds, include_steps: false })
  for (const invalid of [
    startSteps, startSteps + delta, disabled + firstView, startSteps + firstView + frame('step.delta', { position: 0, text: '片段' }),
    startSteps + event('run.snapshot', runningView, '12'), startSteps + firstView + event('step.thinking', { position: 0, text: '思考' }, '12'),
    startSteps + firstView + event('step.delta', { position: 1, text: '越界' }),
    startSteps + firstView + event('step.delta', { position: 0, text: 22 }),
    startSteps + firstView + delta.replace('event: step.delta', 'event: run.completed'),
    startSteps + firstView + event('step.delta', { ...stepSource, node_id: 'root', text: '串角色' }),
    startSteps + firstView + event('step.delta', { ...stepSource, is_main_role: true, text: '串角色' }),
    startSteps + firstView + event('step.thinking', { ...stepSource, kind: 'mcp.call', text: '串节点' }),
    startSteps + firstView + event('step.completed', completed),
    startSteps + completedView + event('step.completed', { ...completed, node_id: 'root' }),
    startSteps + completedView + event('step.completed', { ...completed, is_main_role: true }),
    startSteps + completedView + event('step.completed', { ...completed, text: '伪造正文' }),
    startSteps + completedView + event('step.completed', { ...completed, is_role_result: false }),
    startSteps + event('run.snapshot', { ...runningView, steps: [{ ...runningStep, is_role_result: true }] }),
    startSteps + event('run.snapshot', { ...runningView, steps: [{ ...runningStep, node_id: 12 }] }),
    startSteps + event('run.snapshot', { ...runningView, steps: [{ ...runningStep, is_main_role: 'false' }] }),
    startSteps + firstView + event('run.progress', { ...harnessIds, completed_steps: 1 }),
    startSteps + firstView + event('message.delta', { text: '混用' }),
    startSteps + firstView + event('run.snapshot', { ...runningView, revision: 1 }),
    startSteps + event('run.snapshot', { ...runningView, previews_hidden: true }) + delta,
    startSteps + event('run.snapshot', { ...runningView, steps: [{ ...runningStep, status: 'succeeded' }] }) + delta,
    ...[{ origin: 'plaza' }, { include_steps: false }, { run_id: '12' }, { conversation_id: '23' }, { revision: 0 },
      { steps: [runningStep, runningStep] }, { steps: [{ ...runningStep, thinking: 1 }] }, { steps: [null] },
    ].map(patch => startSteps + event('run.snapshot', { ...runningView, ...patch })),
  ]) {
    stream = invalid + endSteps
    const reply = await sendDebug(base, 'run', input, key, signal)
    assert.equal(reply.interrupted, true, invalid)
    assert.equal(reply.answer, undefined)
  }
  stream = startSteps + firstView
  assert.equal((await sendDebug(base, 'run', input, key, signal)).interrupted, true)
  stream = disabled + event('message.delta', { text: '合法降级' }) + endSteps
  const result = await sendDebug(base, 'run', input, key, signal)
  assert.equal(result.answer, finalAnswer.answer)
  assert.equal(result.steps, undefined)
  for (const is_main_role of [true, undefined]) {
    const source = { ...stepSource, node_id: 'coordinator', is_main_role }
    stream = startSteps + event('run.snapshot', { ...runningView, steps: [{ ...runningStep, ...source }] }) +
      event('step.delta', { ...source, text: '正文' }) + endSteps
    const reply = await sendDebug(base, 'run', input, key, signal)
    assert.equal(reply.outcome, 'success')
    assert.equal(reply.steps?.[0].is_main_role, is_main_role)
    assert.equal(reply.steps?.[0].node_id, source.node_id)
    assert.equal(reply.steps?.[0].text, '正文')
  }
  stream = startSteps + event('run.snapshot', { ...runningView, previews_hidden: true,
    steps: [{ ...runningStep, text: '隐藏正文', thinking: '隐藏思考', assignment: '内部任务' }] }) + endSteps
  const hidden = await sendDebug(base, 'run', input, key, signal)
  assert.equal(hidden.previewsHidden, true)
  assert.doesNotMatch(JSON.stringify(hidden), /隐藏正文|隐藏思考|内部任务/)
})

test('工作流步骤按节点 ID 核对快照和完成事件，公开内容不含工作流参数或所属角色的内部 ID', async t => {
  const input: DebugParams = { ...params, mode: 'harness', include_steps: true }
  const step = { ...runningStep, status: 'succeeded', node_id: 'team.review_copy', kind: 'workflow' }
  const snapshot = { ...runningView, ...finalAnswer, steps: [{ ...step, node_role_id: 'internal-role',
    workflow: { binding_id: 'private' }, text: '内部参数', thinking: '内部返回值' }] }
  const finish = (node_id: string) => sse(startSteps + event('run.snapshot', snapshot) +
    event('step.completed', { ...step, node_id }) + endSteps)
  let response: Response
  t.mock.method(globalThis, 'fetch', async () => response)
  for (response of [finish(step.node_id), Response.json({ status: 0, data: snapshot })]) {
    const result = await sendDebug(base, 'run', input, key, signal)
    assert.equal(result.outcome, 'success')
    assert.deepEqual(result.steps, [step])
    assert.doesNotMatch(JSON.stringify(result), /internal-role|private|内部参数|内部返回值/)
  }
  response = finish('reviewer')
  assert.equal((await sendDebug(base, 'run', input, key, signal)).interrupted, true)
})

test('过程快照保留待审批和失败终态，JSON 查询和同步结果按运行校验，异步提交仅为回执', async t => {
  const input: DebugParams = { ...params, mode: 'harness', include_steps: true }
  const step = { ...runningStep, status: 'succeeded', thinking: '思考' + key, text: '正文', assignment: '私有委派' }
  const fail = { ...harnessIds, status: 'failed', error_code: 'mcp_error', error_message: '工具异常' }
  const waiting = { ...harnessIds, status: 'waiting_approval' }
  let response: Response
  t.mock.method(globalThis, 'fetch', async () => response)
  const read = (id: 'run' | 'result' = 'run') => sendDebug(base, id, input, key, signal)
  response = sse(startSteps + firstView + event('run.waiting_approval', waiting))
  const pause = await read()
  assert.equal(pause.status, 'waiting_approval')
  assert.deepEqual(pause.steps, [runningStep])
  response = sse(startSteps + firstView + event('run.failed', fail))
  assert.equal((await read()).mcpError?.message, fail.error_message)
  const body = { ...finalAnswer, include_steps: true, steps: [step] }
  for (const id of ['run', 'result'] as const) {
    response = Response.json({ status: 0, data: body })
    const reply = await read(id)
    assert.equal(reply.answer, finalAnswer.answer)
    assert.equal(reply.steps?.[0].thinking, '思考[已隐藏 API Key]')
    assert.ok(!JSON.stringify(reply).includes(key))
    assert.doesNotMatch(reply.text, /私有委派/)
  }
  for (const invalid of [{ run_id: '23' }, { include_steps: false }, { steps: 'bad' }]) {
    response = Response.json({ status: 0, data: { ...body, ...invalid } })
    const reply = await read('result')
    assert.equal(reply.outcome, 'failed')
    assert.equal(reply.steps, undefined)
  }
  response = Response.json({ status: 0, data: { ...harnessIds, status: 'queued', steps: [step] } }, { status: 202 })
  assert.equal((await read()).outcome, 'failed')
  response = Response.json({ status: 0, data: { ...harnessIds, status: 'queued' } }, { status: 202 })
  assert.equal((await read()).outcome, 'pending')
})

test('纯图、图文和混合来源按序发送，示例和调试响应隐藏图片地址，追问不重发', async t => {
  const { exampleCode, followUpParams } = await import('@/pages/api-management/operations')
  const url = 'https://example.com/before.png?sig=private_source'
  const attachments = [{ type: 'image' as const, url }, { type: 'image' as const, file_id: 'file_after' }]
  const input = { ...params, query: '', accepts_images: true, attachments }
  for (const mode of ['harness', 'workflow'] as const) {
    const draft = { ...input, mode }
    assert.equal(debugInputError('run', draft), '')
    const body = debugRequest('run', draft).body
    assert.ok(!('query' in body))
    assert.deepEqual(body.attachments, attachments)
    assert.deepEqual(debugRequest('run', { ...draft, query: '比较图片' }).body, { ...body, query: '比较图片' })
    const examples = exampleCode(base, 'run', draft)
    assert.match(examples.curl, /file_after/)
    assert.doesNotMatch(examples.curl + examples.node, /private_source|"query":/)
    assert.equal(followUpParams(draft, '99').attachments, undefined)
  }
  for (const invalid of [null, [null], Array(5).fill(attachments[0]), [{ ...attachments[1], url }],
    [{ type: 'image', url: 'data:image/png;base64,1234' }], [{ type: 'image', url: 'http://example.com/red.png' }]]) {
    assert.match(debugInputError('run', { ...input, attachments: invalid as DebugParams['attachments'] }), /attachments/)
  }
  assert.match(debugInputError('run', { ...input, accepts_images: false }), /不支持/)
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    assert.deepEqual(JSON.parse(String(init.body)).attachments, attachments)
    return Response.json({ status: 1, message: '拒绝读取 ' + url }, { status: 422 })
  })
  assert.doesNotMatch(JSON.stringify(await sendDebug(base, 'run', input, key, signal)), /private_source/)
})

test('本地草稿与示例不上传，提交时才逐张上传，失败时保留顺序和已成功的回执供重试', async t => {
  const { exampleCode } = await import('@/pages/api-management/operations')
  const first = new File(['first-bytes'], 'private-first.png', { type: 'image/png' })
  const second = new File(['second-bytes'], 'private-second.png', { type: 'image/png' })
  const link = { type: 'image' as const, url: 'https://example.com/pic.png?sig=private-link' }
  const existing = { type: 'image' as const, file_id: 'file_existing' }
  const draft: DebugDraft = { ...params, query: '', accepts_images: true, attachments: [
    { type: 'image', file: first }, link, { type: 'image', file: second }, existing,
  ] }
  const files: File[] = []
  const requests: unknown[] = []
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    if (url === base + runPath) {
      requests.push(JSON.parse(String(init.body)))
      return Response.json({ status: 0, data: { run_id: params.runId, conversation_id: params.conversationId, answer: 'ok' } })
    }
    assert.equal(url, base + '/agents/' + params.appId + '/files')
    assert.ok(init.body instanceof FormData)
    const file = init.body.get('file') as File
    files.push(file)
    if (files.length === 2) return new Response('', { status: 422 })
    return Response.json({ status: 0, data: { type: 'image', file_id: file === first ? 'receipt_one' : 'receipt_two',
      width: 2, height: 1, size_bytes: file.size, mime_type: file.type, expires_at: Date.now() + 5000, expired: false } })
  })
  function checkExample() {
    const preview = debugPreviewParams(draft)
    assert.equal(debugDraftError('run', draft), '')
    const example = exampleCode(base, 'run', preview)
    assert.match(example.curl, /file_upload_1.*image-2.png.*file_upload_3.*file_existing/s)
    assert.doesNotMatch(example.curl + example.node, /private-|first-bytes|second-bytes|receipt_|blob:|"query":/)
  }
  checkExample()
  assert.deepEqual(files, [])
  const call = async () => {
    const ready = await prepareDebugRun(base, draft, key, signal, (i, receipt) => {
      const item = draft.attachments![i]
      assert.ok('file' in item)
      if (receipt) draft.attachments![i] = { ...item, receipt }
    })
    return sendDebug(base, 'run', ready, key, signal)
  }
  await assert.rejects(call(), /422/)
  assert.deepEqual(files, [first, second])
  assert.deepEqual(requests, [])
  checkExample()
  await call()
  await call()
  assert.deepEqual(files, [first, second, second])
  const expected = { conversation_id: params.conversationId, request_id: params.requestId, attachments: [
    { type: 'image', file_id: 'receipt_one' }, link, { type: 'image', file_id: 'receipt_two' }, existing,
  ] }
  assert.deepEqual(requests, [expected, expected])
  checkExample()
})

test('未运行的草稿仅补传过期图片，跨域确认期间到期须重新确认，已发送的 request_id 重试保持原 ID', async t => {
  const first = new File(['stale'], 'stale.png', { type: 'image/png' })
  const second = new File(['valid'], 'valid.png', { type: 'image/png' })
  const now = Date.now()
  const draft: DebugDraft = { ...params, accepts_images: true, attachments: [
    { type: 'image', file: first, receipt: { file_id: 'original', expires_at: now - 1 } },
    { type: 'image', file: second, receipt: { file_id: 'retained', expires_at: now + 60000 } },
  ] }
  const oldIDs = [{ type: 'image', file_id: 'original' }, { type: 'image', file_id: 'retained' }]
  const uploaded: File[] = []
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    assert.ok(init.body instanceof FormData)
    uploaded.push(init.body.get('file') as File)
    return Response.json({ status: 0, data: { type: 'image', file_id: 'new', width: 1, height: 1,
      mime_type: first.type, size_bytes: first.size, expires_at: now + 60000, expired: false } })
  })
  assert.equal(needsDebugUpload(draft.attachments![0], now), true)
  await assert.rejects(prepareDebugRun(base, draft, key, signal, () => {}, 0), DebugUploadExpired)
  const sent = submittedDebugDraft(draft)
  assert.equal(needsDebugUpload(sent.attachments![0], now), false)
  const retry = await prepareDebugRun(base, sent, key, signal, () => {}, 0)
  assert.equal(retry.requestId, params.requestId)
  assert.deepEqual(retry.attachments, oldIDs)
  assert.deepEqual(uploaded, [])
  const refreshed = await prepareDebugRun(base, draft, key, signal, () => {}, 1)
  assert.deepEqual(uploaded, [first])
  assert.deepEqual(refreshed.attachments, [{ type: 'image', file_id: 'new' }, oldIDs[1]])
})

test('图片草稿校验涵盖混合来源、批次总大小、必填输入和中止，在校验通过前不访问上传接口', async t => {
  const file = new File(['png'], 'pic.png', { type: 'image/png' })
  const image = { type: 'image' as const, file }
  const large = { type: 'image' as const, file: new File([new Uint8Array(5 * 1024 * 1024)], 'large.png', { type: 'image/png' }) }
  const draft: DebugDraft = { ...params, query: '', accepts_images: true, attachments: [image] }
  const fetch = t.mock.method(globalThis, 'fetch', async () => { throw new Error('unexpected request') })
  assert.match(debugAttachmentError([large, large, large]), /12 MiB/)
  assert.match(debugAttachmentError([image, image, image, image, { type: 'image', file_id: 'existing' }]), /最多/)
  const imageSource = { type: 'image' as const, file_id: 'existing' }
  const fileSource = { type: 'file' as const, file_id: 'file' }
  const limits = { max_files: 6, max_bytes: 1048576, max_total_bytes: 12582912 }
  assert.equal(debugAttachmentError([...Array(4).fill(imageSource), fileSource, fileSource], limits), '')
  assert.match(debugAttachmentError([...Array(5).fill(imageSource), fileSource], limits), /4 张图片/)
  assert.match(debugInputError('run', { ...params, accepts_images: true, file_limits: { ...limits, max_files: 1 },
    attachments: [imageSource, imageSource] }), /1 个附件/)
  for (const change of [
    { accepts_images: false },
    { inputFields: [{ type: 'string' as const, name: 'memo', required: true }] },
    { attachments: [image, { type: 'image' as const, url: 'http://example.com/image.png' }] },
    { attachments: [image, { type: 'image' as const, file: new File(['txt'], 'text.txt', { type: 'text/plain' }) }] },
  ]) {
    await assert.rejects(prepareDebugRun(base, { ...draft, ...change }, key, signal, () => {}))
  }
  await assert.rejects(prepareDebugRun(base, draft, '', signal, () => {}), /API Key/)
  await assert.rejects(prepareDebugRun(base, draft, key, AbortSignal.abort(), () => {}), { name: 'AbortError' })
  assert.equal(fetch.mock.callCount(), 0)
})

test('外部上传只使用授权 Key 和 file 字段，拒绝无效回执', async t => {
  const { uploadDebugImage } = await import('@/api/apiDebug')
  const file = new File(['image'], 'image.png', { type: 'image/png' })
  const data = { type: 'image', file_id: 'file_uploaded', width: 2, height: 1, size_bytes: 5,
    mime_type: file.type, expires_at: Date.now() + 5000, expired: false }
  t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    assert.equal(url, base + '/agents/' + params.appId + '/files')
    assert.equal(init.credentials, 'omit')
    assert.equal(init.redirect, 'error')
    assert.deepEqual(init.headers, { Authorization: 'Bearer ' + key })
    assert.ok(init.body instanceof FormData)
    assert.deepEqual([...init.body.keys()], ['file'])
    assert.equal(init.body.get('file'), file)
    return Response.json({ status: 0, data })
  })
  assert.deepEqual(await uploadDebugImage(base, params.appId, file, key, signal), data)
  data.expired = true
  await assert.rejects(uploadDebugImage(base, params.appId, file, key, signal), /核对/)
})

test('外部文件查重命中与回退都使用真实类型，运行只携带顺序和引用', async t => {
  const file = new File(['raw'], 'data.zip', { type: 'application/zip' })
  const saved = { type: 'file', file_id: 'file_saved', name: file.name, mime_type: 'application/octet-stream',
    size_bytes: file.size, expires_at: Date.now() + 10000, expired: false }
  const draft: DebugDraft = { ...params, query: '', conversationId: '', requestId: '', accepts_files: true, attachments: [{ type: 'file', file }] }
  let hit = true
  let denied = false
  const path = base + '/agents/' + params.appId + '/files'
  const fetch = t.mock.method(globalThis, 'fetch', async (url: string, init: RequestInit) => {
    assert.equal(init.credentials, 'omit')
    assert.equal(init.redirect, 'error')
    if (url.endsWith('/check-upload')) {
      assert.equal(url, path + '/check-upload')
      assert.deepEqual(init.headers, { Authorization: 'Bearer ' + key, 'Content-Type': 'application/json' })
      const body = JSON.parse(String(init.body))
      assert.match(body.sha256, /^[a-f0-9]{64}$/)
      assert.deepEqual({ ...body, sha256: undefined }, { sha256: undefined, type: 'file',
        name: file.name, mime_type: file.type, size_bytes: file.size })
      if (denied) return new Response(null, { status: 404 })
      return Response.json({ status: 0, data: { attachment: hit ? saved : null } })
    }
    assert.equal(url, path)
    assert.ok(init.body instanceof FormData)
    assert.deepEqual([...init.body.keys()], ['file'])
    assert.equal(init.body.get('file'), file)
    return Response.json({ status: 0, data: saved })
  })
  const ready = await prepareDebugRun(base, draft, key, signal, () => {})
  assert.deepEqual(debugRequest('run', ready).body, { attachments: [{ type: 'file', file_id: saved.file_id }] })
  assert.equal(fetch.mock.callCount(), 1)
  hit = false
  assert.deepEqual((await prepareDebugRun(base, draft, key, signal, () => {})).attachments, ready.attachments)
  assert.equal(fetch.mock.callCount(), 3)
  denied = true
  await assert.rejects(prepareDebugRun(base, draft, key, signal, () => {}), /查重失败/)
  assert.equal(fetch.mock.callCount(), 4)
  await assert.rejects(prepareDebugRun(base, { ...draft, accepts_files: false }, key, signal, () => {}))
  assert.equal(fetch.mock.callCount(), 4)
})

test('工作流调试根据开始节点文件参数校验附件并保留绑定字段', async () => {
  const fields: WorkflowInputField[] = [
    { name: 'cover', type: 'file', required: false, accepts_images: true },
    { name: 'reports', type: 'array[file]', required: false, accepts_files: true },
  ]
  const image = { type: 'image' as const, file_id: 'img_1', field: 'cover' }
  const report = { type: 'file' as const, file_id: 'doc_1', field: 'reports' }
  const draft: DebugParams = {
    ...params, mode: 'workflow', accepts_files: true, accepts_images: true,
    inputFields: fields, attachments: [image, report],
  }
  assert.equal(debugInputError('run', draft), '')
  assert.deepEqual(debugRequest('run', draft).body?.attachments, [image, report])
  assert.equal(debugRequest('run', draft).body?.inputs, undefined)
  assert.match(debugInputError('run', { ...draft, attachments: [image, image] }), /最多接收一个/)
  assert.match(debugInputError('run', { ...draft, attachments: [{ ...image, field: 'reports' }] }), /不接收此附件类型/)
  const unbound = { type: 'image' as const, file_id: 'img_1' }
  assert.match(debugInputError('run', { ...draft, attachments: [unbound] }), /选择有效的文件参数/)
  assert.equal(debugInputError('run', { ...draft, inputFields: [fields[0]], attachments: [unbound] }), '')
  assert.match(debugInputError('run', { ...draft, inputs: { cover: 'img_1' } }), /不接受参数/)
  const file = new File(['file contents'], 'report.txt', { type: 'text/plain' })
  const local: DebugDraft = { ...draft, attachments: [
    { type: 'file', file, field: 'reports', receipt: { file_id: 'doc_1', expires_at: Date.now() + 100000 } },
  ] }
  assert.deepEqual(debugPreviewParams(local).attachments, [{ ...report, file_id: 'file_upload_1' }])
  assert.deepEqual((await prepareDebugRun(base, local, key, signal, () => assert.fail('已有上传回执'))).attachments, [report])
})
