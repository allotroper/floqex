import assert from 'node:assert/strict'
import test from 'node:test'
import { runInNewContext } from 'node:vm'
import { renderToStaticMarkup } from 'react-dom/server'
import { debugPreviewParams, type DebugResponse } from '@/api/apiDebug'
import DebugImages from '@/pages/api-management/DebugImages'
import { CallResult } from '@/pages/api-management/ApiDocs'
import { Documentation, ErrorCodes, Examples } from '@/pages/api-management/ApiReference'
import { emptyParams, operations, paramsForAgent } from '@/pages/api-management/operations'

const base = 'https://gateway.example.com/api/v1/external'

function readEvents(example: string) {
  return example.trim().split('\n\n').map(block => {
    const [name, line] = block.split('\n')
    const event = JSON.parse(line.slice('data: '.length))
    assert.equal(name, 'event: ' + event.type)
    return event
  })
}

test('接口信息将请求方法和可复制的完整地址放在同一行', () => {
  const paths = {
    run: ['POST', '/agents/{app_id}/runs'],
    list: ['GET', '/agents'],
    result: ['GET', '/agents/{app_id}/runs/{run_id}'],
    decide: ['POST', '/agents/{app_id}/runs/{run_id}/approvals/{approval_id}'],
  }
  assert.deepEqual(operations.map(op => op.id).sort(), Object.keys(paths).sort())
  for (const operation of operations) {
    const [method, path] = paths[operation.id]
    const html = renderToStaticMarkup(<Documentation operation={operation} base={base} />)
    const row = html.match(/<dt>接口地址<\/dt><dd>(.*?)<\/dd>/s)?.[1] ?? ''
    assert.equal(row.replace(/<[^>]*>/g, ''), method + base + path)
    assert.match(row, /aria-label="复制接口地址"/)
    assert.doesNotMatch(html, /基础地址|接口路径/)
    assert.doesNotMatch(html, /Harness|Agent\s*智能体/)
    if (operation.id === 'list') {
      assert.match(html, /<code>harness<\/code> 表示 Agent/)
      assert.match(html, /<code>workflow<\/code> 表示工作流/)
    }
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
  assert.match(html, /run\.waiting_approval/)
  assert.match(html, /data\.approvals.*提交审批决定/)
  assert.match(html, /runs:approve/)
  assert.match(html, /待我审批/)
  assert.match(html, /服务账号/)
  assert.match(html, /个人凭据/)
  assert.doesNotMatch(html, /暂不支持引用其他智能体/)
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
  assert.equal(examples.length, 5)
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
  const events = readEvents(examples[3])
  assert.equal(events[0].type, 'run.started')
  const run_id = events[0].data.run_id
  assert.match(run_id, /^[1-9]\d*$/)
  assert.equal(events[0].data.conversation_id, data.conversation_id)
  assert.ok(events.every(e => e.run_id === run_id))
  assert.deepEqual(events.map(e => e.type), ['run.started', 'run.snapshot', 'step.thinking', 'step.delta', 'run.snapshot', 'step.completed', 'run.completed'])
  assert.equal(events[1].data.include_steps, true)
  assert.equal(events[1].data.origin, 'api')
  assert.equal(events[4].data.steps[0].thinking, events[2].data.text)
  assert.equal(events[4].data.steps[0].text, events[3].data.text)
  for (const index of [2, 3, 5]) {
    assert.equal(events[index].data.node_id, 'root')
    assert.equal(events[index].data.role_name, '主智能体')
    assert.equal(events[index].data.is_main_role, true)
    assert.equal(events[index].data.kind, 'agent.turn')
    assert.equal(events[index].data.position, 0)
  }
  assert.equal(events[5].data.is_role_result, true)
  assert.equal(events[5].data.thinking, undefined)
  const { pickResult: pick, workflowStatus } = runInNewContext(
    examples[2].replace(/&amp;/g, '&').replace(/&gt;/g, '>') + '\n({ pickResult, workflowStatus })')
  const reviewer = { ...events[5], data: { ...events[5].data, position: 1, node_id: 'reviewer', role_name: '审校员', is_main_role: false, text: '复核结果' } }
  const interim = { ...reviewer, data: { ...reviewer.data, is_role_result: false, text: '过渡语' } }
  const selected = (filter?: { main?: boolean; nodeId?: string }) =>
    [...events, reviewer, interim].map(ev => pick(ev, filter)).filter(Boolean)
  assert.deepEqual(selected(), [data.answer])
  assert.deepEqual(selected({ main: true }), [events[5].data.text])
  assert.deepEqual(selected({ nodeId: 'reviewer' }), ['复核结果'])
  assert.deepEqual(selected({ nodeId: 'root' }), [events[5].data.text])
  assert.deepEqual(selected({ nodeId: 'unknown' }), [])
  const workflow = { node_id: 'review_copy', kind: 'workflow', position: 1, status: 'succeeded' }
  const replay = { type: 'run.snapshot', data: { steps: [reviewer.data, workflow, { ...workflow, position: 3, status: 'running' }] } }
  assert.deepEqual(JSON.parse(JSON.stringify(workflowStatus(replay, 'review_copy'))), [
    { position: 1, status: 'succeeded' }, { position: 3, status: 'running' },
  ])
  assert.equal(workflowStatus(replay, 'reviewer').length, 0)
  assert.match(html, /编排画布.*节点 ID.*主智能体的角色名称和节点 ID 只读.*root/s)
  assert.match(html, /子角色.*工作流.*node_id.*start.*end/s)
  assert.match(html, /工作流.*data\.kind.*workflow.*data\.node_id.*不返回工作流/s)
  assert.doesNotMatch(html, /\brole_id\b|角色 ID/)
  assert.match(html, /include_steps.*message\.delta/s)
  assert.match(html, /查看 SSE 事件/)
  assert.equal(events.filter(e => e.type === 'step.delta').map(e => e.data.text).join(''), data.answer)
  assert.deepEqual(events[events.length - 1], { type: 'run.completed', run_id, data: { ...data, run_id, include_steps: true } })
})

test('文档独立于当前发布配置，运行记录与审批接口说明如何继续接收 SSE', () => {
  for (const operation of operations) {
    const html = renderToStaticMarkup(<Documentation operation={operation} base={base} />)
    assert.doesNotMatch(html, /当前发布|旧版|新版|旧发布|旧记录|run\.progress|progress=steps|completed_steps/)
    assert.equal(html.includes('text/event-stream'), operation.id !== 'list')
    assert.equal(html.includes('run.completed'), operation.id !== 'list')
    assert.equal(html.includes('HTTP 202'), operation.id === 'run')
    if (operation.id !== 'decide' && operation.id !== 'result') continue
    assert.match(html, /Accept<\/code><small>请求头 · 选填.*text\/event-stream, application\/json/)
    assert.match(html, /原运行的发布快照.*非流式.*JSON.*Content-Type/)
    assert.match(html, /重连时清空旧预览.*message\.delta.*run\.completed.*data\.answer.*run\.waiting_approval.*run\.failed/s)
    if (operation.id === 'decide') {
      assert.match(html, /拒绝时始终返回 JSON/)
      assert.match(html, /本次 POST 响应.*agents:run.*runs:approve.*无需.*request_id.*轮询.*command_id.*不会重复执行/)
    } else {
      assert.match(html, /普通查询默认返回 JSON/)
      assert.match(html, /发起 GET.*只需.*runs:read/)
    }
    const example = html.match(/恢复 SSE 示例 · HTTP 200.*?<pre[^>]*>(.*?)<\/pre>/s)![1].replace(/&quot;/g, '"')
    const events = readEvents(example)
    assert.equal(events[0].type, 'run.started')
    assert.match(events[0].data.run_id, /^[1-9]\d*$/)
    assert.equal(events.find(e => e.type === 'run.snapshot')?.data.run_id, events[0].data.run_id)
    assert.match(html, /过程节点内容.*run\.snapshot.*step\.delta.*step\.thinking/s)
    const last = events[events.length - 1]
    assert.equal(last.type, 'run.completed')
    assert.equal(last.data.run_id, events[0].data.run_id)
    assert.equal(last.data.conversation_id, events[0].data.conversation_id)
    assert.ok(last.data.answer)
  }
})

test('两类智能体的异步示例都支持续聊与查询，运行记录说明会话 ID', () => {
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
  assert.match(html, /data\.conversation_id/)
  assert.match(html, /waiting_approval/)
  assert.match(html, /data\.approvals/)
  const response = JSON.parse(html.match(/<pre[^>]*>(.*?)<\/pre>/s)![1].replace(/&quot;/g, '"'))
  assert.match(response.data.run_id, /^[1-9]\d*$/)
  assert.ok(response.data.answer && response.data.conversation_id)
})

test('调用和运行记录的等待响应直接提供 MCP 审批项，决定回执对应同一次调用', () => {
  function reference(id: 'run' | 'result' | 'decide') {
    const operation = operations.find(op => op.id === id)!
    const html = renderToStaticMarkup(<Documentation operation={operation} base={base} />)
    const grants = html.match(/<dt>所需权限<\/dt><dd>(.*?)<\/dd>/s)![1]
    if (id === 'decide') {
      assert.match(grants, /runs:approve/)
      assert.match(grants, /agents:run/)
      assert.match(html, /run_id<\/code><small>路径 · 必填/)
      assert.doesNotMatch(html, /query<\/code><small>|request_id<\/code><small>/)
    } else {
      assert.doesNotMatch(grants, /runs:approve/)
      assert.match(html, /agents:run.*runs:approve.*data\.approvals/)
      assert.match(html, /未授权.*不返回/)
      assert.match(html, /Unix.*秒/)
    }
    assert.match(html, /待我审批/)
    assert.match(html, /runs:read/)
    assert.doesNotMatch(html, /查询待审批项/)
    const examples = [...html.matchAll(/<pre[^>]*>(.*?)<\/pre>/gs)]
    const response = JSON.parse(examples[id === 'decide' ? 0 : examples.length - 1][1].replace(/&quot;/g, '"'))
    assert.equal(response.status, 0)
    assert.match(response.data.run_id, /^[1-9]\d*$/)
    return { html, data: response.data }
  }
  const pending = reference('run')
  assert.match(pending.html, /run\.waiting_approval<\/code><\/td><td>.*data\.approvals/)
  assert.equal(pending.data.status, 'waiting_approval')
  assert.match(pending.data.conversation_id, /^[1-9]\d*$/)
  assert.equal('answer' in pending.data, false)
  assert.equal('error_code' in pending.data, false)
  assert.deepEqual(reference('result').data, pending.data)
  const [confirm, admin] = pending.data.approvals
  assert.equal(confirm.policy, 'confirm')
  assert.equal(confirm.can_approve, true)
  assert.equal(admin.policy, 'admin')
  assert.equal(admin.can_approve, false)
  for (const item of [confirm, admin]) {
    assert.match(item.approval_id, /^[1-9]\d*$/)
    assert.equal(item.revision, 1)
    assert.match(item.effect, /^(read|write)$/)
    assert.ok(item.tool_name && Array.isArray(item.argument_keys))
    assert.ok(Number.isInteger(item.expires_at) && item.expires_at > 0 && item.expires_at < 1e11)
    assert.equal('arguments' in item, false)
  }
  const decision = reference('decide')
  assert.match(decision.html, /data\.approvals/)
  assert.match(decision.html, /approval_id<\/code><small>路径 · 必填/)
  for (const field of ['command_id', 'expected_revision', 'decision']) {
    assert.ok(decision.html.includes(field + '</code><small>正文 · 必填'))
  }
  assert.match(decision.html, /原样重试/)
  assert.match(decision.html, /approved/)
  assert.deepEqual(decision.data, { run_id: pending.data.run_id, approval_id: confirm.approval_id, status: 'rejected' })
})

test('MCP 审批示例提示替换运行和审批标识，未选择决定时展示拒绝示例', () => {
  const list = renderToStaticMarkup(<Examples id="result" base={base} params={emptyParams} />)
  assert.match(list, /<code>RUN_ID<\/code>/)
  assert.doesNotMatch(list, /APPROVAL_ID|未填写问题/)
  const decide = renderToStaticMarkup(<Examples id="decide" base={base} params={emptyParams} />)
  assert.match(decide, /<code>RUN_ID<\/code>/)
  assert.match(decide, /<code>APPROVAL_ID<\/code>/)
  assert.match(decide, /拒绝/)
  assert.match(decide, /&quot;decision&quot;:\s*&quot;reject&quot;/)
  assert.doesNotMatch(decide, /未填写问题/)
  const approved = renderToStaticMarkup(<Examples id="decide" base={base} params={{
    ...emptyParams, appId: '12', runId: '34', approvalId: '56', decision: 'approve', revision: '1', commandId: 'review-123',
  }} />)
  assert.ok(approved.includes(base + '/agents/12/runs/34/approvals/56'))
  assert.match(approved, /&quot;decision&quot;:\s*&quot;approve&quot;/)
  assert.match(approved, /Accept: text\/event-stream, application\/json/)
  assert.doesNotMatch(approved, /RUN_ID|APPROVAL_ID|示例使用/)
  const params = { ...emptyParams, appId: '12', mode: 'harness' as const, stream: true }
  const run = renderToStaticMarkup(<Examples id="run" base={base} params={params} />)
  assert.match(run, /cURL · 恢复 SSE.*Accept: text\/event-stream, application\/json/s)
  const resumed = renderToStaticMarkup(<Examples id="result" base={base} params={{ ...params, resumeStream: true }} />)
  assert.match(resumed, /Content-Type.*Accept: text\/event-stream, application\/json/s)
  assert.doesNotMatch([run, resumed, approved, list, decide].join(''), /旧版|新版|旧发布|run\.progress|progress=steps|completed_steps/)
  for (const json of [list, decide]) assert.doesNotMatch(json, /Accept: text\/event-stream/)
})

test('错误码区分 Harness 会话不可访问、上轮未结束与重复请求标识', () => {
  const html = renderToStaticMarkup(<ErrorCodes />)
  assert.match(html, /404<\/dt><dd>[^<]*会话 ID/)
  assert.match(html, /409<\/dt><dd>[^<]*原样重试[^<]*request_id[^<]*inputs[^<]*等待上一轮结束/)
  assert.match(html, /422<\/dt><dd>[^<]*request_id[^<]*首尾空白/)
  assert.match(html, /403<\/dt><dd>[^<]*管理员/)
  assert.match(html, /409<\/dt><dd>[^<]*运行记录/)
  assert.match(html, /422<\/dt><dd>[^<]*expected_revision/)
  assert.match(html, /422 提示 MCP 工具不可用.*同步工具.*重新绑定工具并发布智能体/)
  assert.match(html, /approval_rejected/)
  assert.match(html, /approval_expired/)
})

test('调用、查询和错误码说明 MCP 服务端错误字段，区分查询 HTTP 200 与工具失败', () => {
  const doc = (id: 'run' | 'result') => renderToStaticMarkup(
    <Documentation operation={operations.find(op => op.id === id)!} base={base} />,
  )
  const result = doc('result')
  for (const html of [doc('run'), result, renderToStaticMarkup(<ErrorCodes />)]) {
    for (const field of ['error_message', 'tool_name', 'mcp_http_status', 'mcp_rpc_code']) {
      assert.ok(html.includes('data.' + field), field)
    }
    assert.match(html, /needs_reconciliation/)
  }
  const example = result.match(/MCP 调用失败示例 · HTTP 200.*?<pre[^>]*>(.*?)<\/pre>/s)![1]
  const { status, data } = JSON.parse(example.replace(/&quot;/g, '"'))
  assert.equal(status, 0)
  assert.equal(data.status, 'failed')
  assert.equal(data.error_code, 'mcp_error')
  assert.equal(data.mcp_http_status, 429)
  assert.ok(data.tool_name && data.error_message)
})

test('MCP 错误以可复制的纯文本独立展示，保留响应正文，兼容无详情记录', () => {
  const failure: DebugResponse = {
    httpStatus: 200, elapsedMs: 9, outcome: 'failed', status: 'failed', text: '{"error_code":"mcp_error"}',
    mcpError: { message: '请求失败\n<script>内容</script>', toolName: 'read_report', httpStatus: 429, rpcCode: 0 },
  }
  const render = (response: DebugResponse) => renderToStaticMarkup(
    <CallResult id="result" busy={false} failure="" response={response} />,
  )
  const html = render(failure)
  assert.match(html, /调用失败.*HTTP 200.*MCP 服务端错误.*read_report.*上游 HTTP 429.*JSON-RPC 0/)
  assert.match(html, /aria-label="复制MCP 错误信息"/)
  assert.match(html, /请求失败\n&lt;script&gt;内容&lt;\/script&gt;.*响应正文.*mcp_error/)
  assert.doesNotMatch(html, /<script>|调用成功|沿用会话追问/)
  assert.match(render({ ...failure, status: 'needs_reconciliation' }), /写入结果待核对.*避免重复执行/s)
  const old = render({ ...failure, mcpError: undefined })
  assert.doesNotMatch(old, /MCP 服务端错误/)
  assert.match(old, /调用失败.*响应正文.*mcp_error/)
})

test('API 调试展示待审批入口与查询操作，禁止将待审批提示为调用失败或允许继续追问', () => {
  for (const [id, httpStatus, stream] of [['run', 202, false], ['run', 200, true], ['result', 200, false]] as const) {
    const response: DebugResponse = {
      httpStatus, stream, elapsedMs: 7, outcome: 'pending', status: 'waiting_approval', runId: '456', conversationId: '789', text: '{}',
    }
    const view = (canRead: boolean) => renderToStaticMarkup(
      <CallResult id={id} response={response} busy={false} failure=""
        continueChat={() => {}} queryRun={canRead ? () => {} : undefined} />,
    )
    const result = view(true)
    assert.match(result, /等待审批/)
    assert.match(result, /href="\/mcp\/approvals"/)
    assert.match(result, /签发人.*管理员/)
    assert.match(result, /runs:approve/)
    assert.doesNotMatch(result, /查询待审批项|填写审批决定/)
    assert.match(result, stream ? /456.*恢复 SSE/ : /456.*查询/)
    assert.doesNotMatch(result, /调用成功|调用失败|沿用会话追问|异步 JSON/)
    assert.match(view(false), /runs:read/)
    assert.doesNotMatch(view(false), /带入运行 ID 查询结果|再次查询|恢复 SSE/)
  }
})

test('调试器只允许带入可确认的审批项，批准回执不作为智能体最终回答', () => {
  const item = { revision: 1, expires_at: 2100000000, argument_keys: ['sku'], effect: 'write' as const }
  const result: DebugResponse = { runId: '42', text: '{}', elapsedMs: 9, httpStatus: 200, outcome: 'success' }
  for (const [id, httpStatus, stream] of [['run', 202, false], ['run', 200, true], ['result', 200, false]] as const) {
    const list = renderToStaticMarkup(<CallResult id={id} busy={false} failure="" chooseApproval={() => {}}
      response={{ ...result, httpStatus, stream, status: 'waiting_approval', outcome: 'pending', conversationId: '88', approvals: [
        { ...item, approval_id: '101', tool_name: 'save', policy: 'confirm', can_approve: true },
        { ...item, approval_id: '102', tool_name: 'publish', policy: 'admin', can_approve: false },
      ] }} />)
    assert.equal(list.match(/填写审批决定/g)?.length, 1)
    assert.match(list, /save.*101.*填写审批决定/)
    assert.match(list, /publish.*管理员.*待我审批/)
    assert.doesNotMatch(list, /查询待审批项|调用成功|沿用会话追问/)
  }
  const done = renderToStaticMarkup(<CallResult id="decide" busy={false} failure="" queryRun={() => {}}
    continueChat={() => {}} response={{ ...result, status: 'approved' }} />)
  assert.match(done, /已批准.*查询运行记录/)
  assert.doesNotMatch(done, /调用成功|沿用会话追问/)
})

test('审批和查询续接 SSE 时显示最终回答、后续审批或中断恢复操作', () => {
  const started = { stream: true, runId: '42', conversationId: '88', elapsedMs: 9, httpStatus: 200 }
  const preview = renderToStaticMarkup(<CallResult id="run" busy failure=""
    response={{ ...started, outcome: 'pending', status: 'running', completedSteps: 9, text: '**增量**' }} />)
  assert.match(preview, /正在接收.*流式 SSE.*已完成 9 步.*<strong>增量<\/strong>/)
  assert.doesNotMatch(preview, /调用成功|沿用会话追问|run.completed|复制回答|<details/)
  const answer = '**最终回答**\n\n<script>abc</script> ![图片](https://example.com/track) [跳转](javascript:bad)'
  const events = 'data: {"type":"message.delta"}\n\ndata: {"type":"run.completed"}\n\n'
  for (const id of ['run', 'decide', 'result'] as const) {
    const html = renderToStaticMarkup(<CallResult id={id} busy={false} failure="" continueChat={() => {}}
      response={{ ...started, outcome: 'success', status: 'succeeded', text: '{}', answer, events }} />)
    assert.match(html, /调用成功.*流式 SSE.*复制回答.*<strong>最终回答<\/strong>.*<details[^>]*>.*复制SSE 事件.*message\.delta.*run\.completed/s)
    assert.match(html, /沿用会话追问/)
    assert.doesNotMatch(html, /<details[^>]*open|<img|<script>|href="javascript:|已批准|已拒绝|查询运行记录|再次查询|恢复 SSE/)
  }
  for (const id of ['decide', 'result'] as const) {
    const render = (extra: Partial<DebugResponse>, canRead = true) => renderToStaticMarkup(
      <CallResult id={id} busy={false} failure="" continueChat={() => {}} chooseApproval={() => {}}
        queryRun={canRead ? () => {} : undefined} response={{
          ...started, text: '{}', outcome: 'success', status: 'succeeded', ...extra,
        }} />,
    )
    const another: Partial<DebugResponse> = { status: 'waiting_approval', outcome: 'pending', text: '{}', approvals: [{
      approval_id: '102', revision: 2, tool_name: 'second', effect: 'read', policy: 'confirm',
      argument_keys: [], can_approve: true, expires_at: 2100000000,
    }] }
    assert.match(render(another), /填写审批决定.*恢复 SSE/)
    const waiting = render(another, false)
    assert.match(waiting, /等待审批.*second.*填写审批决定.*流式响应/)
    assert.doesNotMatch(waiting, /runs:read|恢复 SSE|已拒绝|调用成功|沿用会话追问/)
    const interrupted = { outcome: 'failed' as const, status: 'failed', interrupted: true, text: '响应流中断' }
    assert.match(render(interrupted), /接收中断.*恢复 SSE/)
    assert.doesNotMatch(render(interrupted, false), /恢复 SSE/)
    if (id === 'decide') assert.match(render(interrupted, false), /command_id.*原样重试/)
    assert.doesNotMatch(render({ ...interrupted, interrupted: false }), /恢复 SSE|已拒绝|沿用会话追问/)
  }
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

test('调试结果分别展示步骤正文、思考和最终回答，过程中的不可信内容只作为文本，等待审批时仍可继续', () => {
  const step = { position: 0, node_id: 'root', role_name: '分析助手', kind: 'agent.turn', status: 'running',
    thinking: '核对 <img src="https://example.invalid">', text: '中间草稿 <script>danger()</script>' }
  const data: DebugResponse = { runId: '123', conversationId: '456', httpStatus: 200, elapsedMs: 2, stream: true,
    outcome: 'pending', text: '', steps: [step] }
  const render = (patch: Partial<DebugResponse>, busy = false) => renderToStaticMarkup(
    <CallResult id="run" busy={busy} failure="" response={{ ...data, ...patch }} queryRun={() => {}} />)
  const live = render({}, true)
  assert.match(live, /过程节点.*分析助手.*思考过程.*核对.*中间草稿/s)
  assert.match(live, /主智能体.*node_id=root.*agent\.turn.*position=0/s)
  const main = { ...step, node_id: 'coordinator', is_main_role: true, is_role_result: true, status: 'succeeded' }
  assert.match(render({ steps: [main] }), /主智能体.*node_id=coordinator.*角色结果/s)
  const child = render({ steps: [{ ...main, node_id: 'reviewer', is_main_role: false }] })
  assert.match(child, /node_id=reviewer.*角色结果/s)
  assert.doesNotMatch(child, /主智能体/)
  const workflow = render({ steps: [{ ...main, node_id: 'check_copy', kind: 'workflow', is_role_result: false }] })
  assert.match(workflow, /工作流.*分析助手.*node_id=check_copy/s)
  assert.doesNotMatch(workflow, /核对|中间草稿|角色结果|role_id=/)
  assert.doesNotMatch(live, /<img|<script>|智能体回答|调用成功/)
  assert.doesNotMatch(render({ previewsHidden: true }, true), /核对|中间草稿/)
  const done = { outcome: 'success' as const, status: 'succeeded', answer: '最终回答' }
  assert.match(render(done), /过程节点.*智能体回答.*最终回答.*查看 SSE 事件/s)
  assert.match(render({ ...done, stream: false }), /过程节点.*智能体回答.*最终回答.*查看 JSON 响应/s)
  assert.match(render({ status: 'waiting_approval' }), /等待审批.*恢复 SSE.*过程节点/s)
  assert.doesNotMatch(render({ steps: undefined, ...done }), /过程节点/)
})

test('本地图片只出现在调试草稿中，示例不包含文件信息，结果区区分上传和运行', () => {
  const file = new File(['private-content'], 'private-file-name.png', { type: 'image/png' })
  const sources = [{ type: 'image' as const, file }]
  const html = renderToStaticMarkup(<DebugImages sources={sources} disabled={false} change={() => {}} onError={() => {}} />)
  assert.match(html, /待发送.*private-file-name.png.*选择图片.*发起调用时/s)
  const params = debugPreviewParams({ ...emptyParams, appId: '1', accepts_images: true, attachments: sources })
  const example = renderToStaticMarkup(<Examples id="run" params={params} base={base} />)
  assert.match(example, /file_upload_1/)
  assert.doesNotMatch(example, /private-|blob:/)
  const progress = renderToStaticMarkup(<CallResult id="run" busy uploading={0} failure="" />)
  assert.match(progress, /正在准备附件 1/)
  assert.doesNotMatch(progress, /正在等待响应/)
})

test('发布版本不接图时保留附件入口和配置提示，禁止添加或读取旧草稿', () => {
  const html = renderToStaticMarkup(<DebugImages sources={[{ type: 'image', file_id: 'file_previous' }]}
    disabled={false} unavailableReason="请开启接收本轮图片并重新发布。" change={() => {}} onError={() => {}} />)
  assert.match(html, /role="status">请开启接收本轮图片并重新发布。/)
  assert.match(html, /type="file"[^>]*disabled/)
  for (const label of ['选择图片', '添加图片链接', '填写 ID']) {
    assert.match(html, new RegExp('<button[^>]+disabled[^>]*>[^]*?</svg>' + label + '</button>'))
  }
  assert.doesNotMatch(html, /file_previous/)
})

test('公开文档覆盖上传、纯图、图文、顺序、有效期及查询审批恢复', () => {
  const html = renderToStaticMarkup(<Documentation operation={operations.find(op => op.id === 'run')!} base={base} />)
  assert.match(html, /POST \/agents\/\{app_id\}\/files/)
  assert.match(html, /multipart\/form-data/)
  assert.match(html, /attachments.*file_id.*url/s)
  assert.match(html, /仅发图.*图文混合.*到期.*恢复审批.*换序/s)
})


test('文件调试可以独立启用，附件 ID 进入示例但本地文件名和内容不外露', () => {
  const sources = [{ type: 'file' as const, file: new File(['raw'], 'private.zip', { type: 'application/zip' }) }]
  const html = renderToStaticMarkup(<DebugImages sources={sources} acceptsImages={false} acceptsFiles disabled={false}
    change={() => {}} onError={() => {}} />)
  assert.match(html, /待发送.*private.zip.*选择文件.*填写文件 ID/s)
  assert.doesNotMatch(html, /解析|提取文字|添加图片链接|<img/)
  const preview = debugPreviewParams({ ...emptyParams, appId: '1', accepts_files: true, attachments: sources })
  const example = renderToStaticMarkup(<Examples id="run" params={preview} base={base} />)
  assert.match(example, /file_upload_1/)
  assert.doesNotMatch(example, /private.zip|blob:/)
})
