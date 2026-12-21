import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { DebugResponse } from '@/api/apiDebug'
import { CallResult } from '@/pages/api-management/ApiDocs'
import { Documentation, ErrorCodes, Examples } from '@/pages/api-management/ApiReference'
import { operations, paramsForAgent } from '@/pages/api-management/operations'

const base = 'https://gateway.example.com/api/v1/external'

test('接口信息将请求方法和可复制的完整地址放在同一行', () => {
  const paths = {
    run: ['POST', '/agents/{app_id}/runs'],
    list: ['GET', '/agents'],
    result: ['GET', '/agents/{app_id}/runs/{run_id}'],
  }
  for (const operation of operations) {
    const [method, path] = paths[operation.id]
    const html = renderToStaticMarkup(<Documentation operation={operation} base={base} />)
    const row = html.match(/<dt>接口地址<\/dt><dd>(.*?)<\/dd>/s)?.[1] ?? ''
    assert.equal(row.replace(/<[^>]*>/g, ''), method + base + path)
    assert.match(row, /aria-label="复制接口地址"/)
    assert.doesNotMatch(html, /基础地址|接口路径/)
  }
})

test('调用智能体共用一篇接口文档，区分两类参数并给出三种响应示例', () => {
  const run = operations.find(op => op.id === 'run')!
  const html = renderToStaticMarkup(<Documentation operation={run} base={base} />)
  assert.doesNotMatch(html, /当前发布|（当前）/)
  assert.match(html, /conversation_id<\/code><small>正文 · 选填/)
  assert.match(html, /同一 API Key 调用同一智能体/)
  assert.match(html, /续聊时复用会话 ID，每轮都会生成新的运行 ID/)
  assert.doesNotMatch(html, /以下示例展示工作流的响应/)
  assert.match(html, /最近 8 轮成功对话/)
  assert.match(html, /总计不超过 32 KiB/)
  assert.match(html, /广场会话隔离/)
  assert.match(html, /inputs<\/code><small>仅工作流/)
  assert.match(html, /request_id<\/code><small>正文 · 选填/)
  assert.match(html, /1–128 字节.*空字符或首尾空白/)
  assert.match(html, /首次省略会话 ID 时，重试也要省略/)
  assert.match(html, /对象字段顺序不影响匹配/)
  assert.match(html, /重试时可能只回放最终答案/)
  assert.match(html, /已中止或失败的工作流不会自动重新执行/)
  assert.match(html, /input_fields/)
  assert.match(html, /同步和流式调用无需轮询/)
  assert.match(html, /HTTP 202/)
  assert.match(html, /runs:read/)
  assert.match(html, /GET \/agents\/\{app_id\}\/runs\/\{run_id\}/)
  assert.match(html, /application\/json/)
  assert.match(html, /text\/event-stream/)
  assert.match(html, /run\.failed/)
  const headings = [...html.matchAll(/<h4[^>]*>(.*?)<\/h4>/g)].map(m => m[1])
  assert.equal(headings.length, 3)
  assert.match(headings[0], /非流式同步/)
  assert.match(headings[1], /非流式异步/)
  assert.match(headings[2], /流式响应/)

  const examples = [...html.matchAll(/<pre[^>]*>(.*?)<\/pre>/gs)].map(m => m[1].replace(/&quot;/g, '"'))
  assert.equal(examples.length, 3)
  const { status, data } = JSON.parse(examples[0])
  assert.equal(status, 0)
  assert.equal(data.status, 'succeeded')
  assert.ok(data.conversation_id)
  const accepted = JSON.parse(examples[1])
  assert.equal(accepted.status, 0)
  assert.match(accepted.data.run_id, /^[1-9]\d*$/)
  assert.equal(accepted.data.status, 'queued')
  assert.equal(accepted.data.conversation_id, data.conversation_id)
  assert.equal('answer' in accepted.data, false)
  const events = examples[2].trim().split('\n\n').map(line => JSON.parse(line.slice('data: '.length)))
  assert.equal(events[0].type, 'run.started')
  assert.equal(events[0].data.run_id, data.run_id)
  assert.equal(events[0].data.conversation_id, data.conversation_id)
  assert.equal(events.filter(e => e.type === 'message.delta').map(e => e.data.text).join(''), data.answer)
  assert.deepEqual(events[events.length - 1], { type: 'run.completed', data })
})

test('未选择智能体时可查阅三种响应，列表和历史查询仍仅展示 JSON', () => {
  for (const operation of operations) {
    const html = renderToStaticMarkup(<Documentation operation={operation} base={base} />)
    assert.doesNotMatch(html, /当前发布/)
    assert.equal(html.includes('text/event-stream'), operation.id === 'run')
    assert.equal(html.includes('run.completed'), operation.id === 'run')
    assert.equal(html.includes('HTTP 202'), operation.id === 'run')
  }
})

test('两类智能体的异步示例都支持续聊与查询，历史记录可能缺省会话 ID', () => {
  for (const mode of ['workflow', 'harness'] as const) {
    const params = { ...paramsForAgent({ id: '123', name: '助手', mode, async: true }), conversationId: '789', requestId: 'retry-1' }
    const code = renderToStaticMarkup(<Examples id="run" base={base} params={params} />)
    assert.match(code, /cURL · 查询异步结果/)
    assert.ok(code.includes(base + '/agents/123/runs/$RUN_ID'))
    assert.ok(code.includes('&quot;conversation_id&quot;:&quot;789&quot;'))
    assert.ok(code.includes('&quot;request_id&quot;:&quot;retry-1&quot;'))
  }
  const result = operations.find(op => op.id === 'result')!
  const html = renderToStaticMarkup(<Documentation operation={result} base={base} />)
  assert.match(html, /旧记录可能缺少会话 ID/)
  const response = JSON.parse(html.match(/<pre[^>]*>(.*?)<\/pre>/s)![1].replace(/&quot;/g, '"'))
  assert.match(response.data.run_id, /^[1-9]\d*$/)
  assert.ok(response.data.answer && response.data.conversation_id)
})

test('错误码区分 Harness 会话不可访问、上轮未结束与重复请求标识', () => {
  const html = renderToStaticMarkup(<ErrorCodes />)
  assert.match(html, /404<\/dt><dd>[^<]*会话 ID/)
  assert.match(html, /409<\/dt><dd>[^<]*原样重试[^<]*request_id[^<]*inputs[^<]*等待上一轮结束/)
  assert.match(html, /422<\/dt><dd>[^<]*request_id[^<]*首尾空白/)
})

test('仅有效异步受理允许带入查询，缺权限提醒，未完成可再次查询，成功才可追问', () => {
  const accepted: DebugResponse = {
    httpStatus: 202, elapsedMs: 3, outcome: 'pending', status: 'succeeded', runId: '456', conversationId: '789', text: '{}',
  }
  const render = (response: DebugResponse, canRead = true) => renderToStaticMarkup(
    <CallResult id={response.httpStatus === 202 ? 'run' : 'result'} response={response} busy={false} failure=""
      continueChat={() => {}} queryRun={canRead ? () => {} : undefined} />,
  )
  assert.match(render(accepted), /已受理/)
  assert.match(render(accepted), /带入运行 ID 查询结果/)
  assert.doesNotMatch(render(accepted), /调用成功|沿用会话追问/)
  assert.match(render(accepted, false), /runs:read/)
  assert.doesNotMatch(render(accepted, false), /带入运行 ID 查询结果/)
  assert.doesNotMatch(render({ ...accepted, outcome: 'failed' }), /已受理|查询结果|调用成功/)
  const result = { ...accepted, httpStatus: 200 }
  assert.match(render({ ...result, status: 'running' }), /再次查询/)
  assert.match(render({ ...result, outcome: 'success' }), /沿用会话追问/)
  assert.doesNotMatch(render({ ...result, outcome: 'success', conversationId: undefined }), /沿用会话追问/)
  assert.doesNotMatch(render({ ...result, outcome: 'failed' }), /再次查询|调用成功|沿用会话追问/)
})
