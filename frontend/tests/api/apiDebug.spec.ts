import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { debugInputError, debugKeyError, debugRequest, sendDebug, type DebugParams, type DebugResponse } from '@/api/apiDebug'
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
  const invalid: Record<WorkflowInputField['type'], string[]> = {
    string: ['a\0b'],
    int: ['1.5', '01', '"5"', '9007199254740992', 'null'],
    float: ['1e400', 'true', 'NaN', 'null'],
    bool: ['False', '0', '"true"'],
    array: ['[', '{}', 'null', '[1,]'],
    object: ['{', '[]', 'null', '"text"'],
  }
  for (const type of Object.keys(invalid) as WorkflowInputField['type'][]) {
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
  assert.deepEqual(JSON.parse(reply.text), {
    type: 'run.completed', data: { ...final, answer: '已完成 [已隐藏 API Key]' },
  })
  assert.ok(!JSON.stringify(reply).includes(key))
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
  assert.equal(done.runId, params.runId)
  assert.equal(done.conversationId, params.conversationId)
  assert.deepEqual(request, { query: params.query, request_id: params.requestId, conversation_id: params.conversationId })
  for (const type of ['run.failed', 'error']) {
    response = sse(start + frame(type, { ...ids, status: 'failed', error_code: 'invalid_model', message: key }))
    const failed = await run()
    assert.equal(failed.outcome, 'failed')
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
