import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { debugInputError, debugKeyError, debugRequest, sendDebug, type DebugParams } from '@/api/apiDebug'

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

test('四个调试接口按契约构造请求，保留长 ID 和原文，省略无关或空字段', () => {
  const { query, runId, conversationId, requestId } = params
  assert.deepEqual(debugRequest('list', params), { method: 'GET', path: '/agents' })
  assert.deepEqual(debugRequest('result', params), { method: 'GET', path: runPath + '/' + runId })
  assert.deepEqual(debugRequest('workflow', params), { method: 'POST', path: runPath, body: { query, conversation_id: conversationId } })
  assert.deepEqual(debugRequest('harness', params), { method: 'POST', path: runPath, body: { query, request_id: requestId } })
  const blank = { ...params, appId: '', requestId: '', conversationId: ' ', runId: '' }
  assert.equal(debugRequest('result', blank).path, '/agents/{app_id}/runs/{run_id}')
  for (const mode of ['workflow', 'harness'] as const) {
    assert.deepEqual(debugRequest(mode, blank).body, { query })
  }
})

test('发送前校验 Key、正整数 ID、UTF-8 字节数和 JSON 上限', () => {
  assert.equal(debugKeyError('  ' + key + '\n'), '')
  for (const badKey of ['', 'Bearer ' + key, key.slice(1), key + 'x', key.replace('-', '.'), 'flq_test••••_01']) {
    assert.match(debugKeyError(badKey), /API Key/)
  }
  assert.equal(debugInputError('list', { ...params, query: '', appId: '' }), '')
  assert.equal(debugInputError('result', { ...params, query: '' }), '')
  assert.equal(debugInputError('workflow', params), '')
  for (const badID of ['0', '01', '+1', '3.14', '1/..', '9223372036854775808']) {
    assert.match(debugInputError('workflow', { ...params, appId: badID }), /智能体/)
    assert.match(debugInputError('workflow', { ...params, conversationId: badID }), /conversation_id/)
    assert.match(debugInputError('result', { ...params, runId: badID }), /run_id/)
  }
  const query = '🚀'.repeat(8192)
  assert.equal(debugInputError('workflow', { ...params, query }), '')
  for (const invalid of [query + 'a', ' \n', 'a\0b']) {
    assert.match(debugInputError('workflow', { ...params, query: invalid }), /query/)
  }
  assert.match(debugInputError('workflow', { ...params, query: '\x01'.repeat(32000) }), /128 KiB/)
  assert.equal(debugInputError('harness', { ...params, requestId: '🚀'.repeat(32) }), '')
  for (const requestId of ['🚀'.repeat(33), 'x\0y']) {
    assert.match(debugInputError('harness', { ...params, requestId }), /request_id/)
  }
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
  const reply = await sendDebug(base, 'workflow', params, ' ' + key + ' ', signal)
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
  assert.deepEqual(JSON.parse(String(sent[0].init.body)), { query: params.query, conversation_id: params.conversationId })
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
  await assert.rejects(sendDebug(base, 'list', params, '', signal), /API Key/)
  await assert.rejects(sendDebug(base, 'list', params, key, AbortSignal.abort(key)), { name: 'AbortError' })
  assert.equal(fetch.mock.callCount(), 0)
})

test('Harness 受理及重放不等于完成，查询检查状态与最终答案', async t => {
  let httpStatus = 202
  const data = { run_id: params.runId, status: 'queued', answer: '' }
  t.mock.method(globalThis, 'fetch', async () => Response.json({ status: 0, data }, { status: httpStatus }))
  for (const status of ['queued', 'running', 'succeeded']) {
    data.status = status
    const reply = await sendDebug(base, 'harness', params, key, signal)
    assert.equal(reply.runId, params.runId)
    assert.equal(reply.status, status)
    assert.equal(reply.outcome, 'pending')
  }
  httpStatus = 200
  for (const status of ['queued', 'running', 'canceled', 'failed', 'needs_reconciliation', 'unknown', 'succeeded']) {
    data.status = status
    const reply = await sendDebug(base, 'result', params, key, signal)
    assert.equal(reply.status, status)
    assert.equal(reply.outcome, ['queued', 'running'].includes(status) ? 'pending' : 'failed')
  }
  data.answer = '最终结果'
  assert.equal((await sendDebug(base, 'result', params, key, signal)).outcome, 'success')
  data.run_id = '123'
  const mismatched = await sendDebug(base, 'result', params, key, signal)
  assert.equal(mismatched.outcome, 'failed')
  assert.equal(mismatched.runId, undefined)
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
