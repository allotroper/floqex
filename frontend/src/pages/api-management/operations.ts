import { debugAccept, debugInputError, debugRequest, type DebugEndpoint, type DebugParams } from '@/api/apiDebug'
import { keyGrantError, scopesForApp, type ApiKey, type ReleasedAgent, type WorkflowInputField } from '@/api/apiManagement'

export const emptyParams: DebugParams = { appId: '', query: '', conversationId: '', requestId: '', runId: '' }

export const operations = [
  { id: 'run', title: '调用智能体', scope: 'agents:run', summary: '调用工作流或 Harness 智能体，按发布配置同步、异步或流式返回。' },
  { id: 'list', title: '列出智能体', scope: 'agents:read', summary: '仅列出当前 API Key 拥有 agents:read 权限的已发布智能体。' },
  { id: 'result', title: '查询运行记录', scope: 'runs:read', summary: '查询异步结果、回查 Harness 运行记录，或恢复原运行的 SSE 响应。' },
  { id: 'decide', title: '提交审批决定', scope: 'runs:approve', summary: '批准或拒绝一次 MCP 工具调用。批准后可在同一响应中继续接收流式回答。' },
] as const
export type Operation = typeof operations[number]

function usableKey(key: ApiKey) {
  return key.enabled === true && key.issuer_valid === true && !keyGrantError(key)
}

// The key picker only needs the first match. The agent picker needs every match.
function allowsApp(key: ApiKey, scope: string) {
  const selected = key.all_apps || key.app_scopes ? undefined : new Set(key.app_ids)
  return (app: ReleasedAgent) => {
    if (selected && !selected.has(app.id)) return false
    const grants = key.app_scopes ? scopesForApp(key, app.id) : key.scopes
    if (!grants.includes(scope)) return false
    // A workflow may have older asynchronous runs even after being republished.
    return scope !== 'runs:approve' || (app.mode === 'harness' && grants.includes('agents:run'))
  }
}

export function agentsFor(id: DebugEndpoint, apps: ReleasedAgent[], key?: ApiKey) {
  if (id === 'list') return []
  if (!key) return id === 'decide' ? apps.filter(app => app.mode === 'harness') : apps
  const operation = operations.find(op => op.id === id)
  return operation && usableKey(key) ? apps.filter(allowsApp(key, operation.scope)) : []
}

export function operationsFor(apps: ReleasedAgent[], key?: ApiKey, endpoint?: DebugEndpoint) {
  const candidates = endpoint ? operations.filter(op => op.id === endpoint) : operations
  if (!key) return candidates
  if (!usableKey(key)) return []
  // The list operation needs no selected agent and may return an empty catalog.
  return candidates.filter(op => {
    if (key.app_scopes && op.id === 'list') return Object.values(key.app_scopes).some(scopes => scopes.includes(op.scope))
    if (!key.app_scopes && !key.scopes.includes(op.scope)) return false
    return op.id === 'list' || apps.some(allowsApp(key, op.scope))
  })
}

export function paramsForAgent(agent?: ReleasedAgent): DebugParams {
  return {
    ...emptyParams,
    appId: agent?.id ?? '',
    mode: agent?.mode,
    stream: agent?.stream ?? false,
    async: agent?.async ?? false,
    inputFields: agent?.mode === 'workflow' ? agent.input_fields : undefined,
    inputs: undefined,
  }
}

export function followUpParams(previous: DebugParams, conversationId: string): DebugParams {
  // A follow-up starts a new run, even when it repeats the previous question.
  return { ...previous, conversationId, query: '', requestId: '', runId: '' }
}

export const inputExamples: Record<WorkflowInputField['type'], string> = {
  string: '示例文本',
  int: '3',
  float: '0.5',
  bool: 'true',
  array: '["示例"]',
  object: '{"key":"value"}',
}

export function sampleParams(mode: DebugParams['mode'], fields?: WorkflowInputField[]) {
  return {
    query: mode === 'harness' ? '请列出组织一次产品评审会的准备事项。' : '请用一句话介绍你的主要能力。',
    inputs: mode !== 'harness' && fields?.length
      ? Object.fromEntries(fields.map(field => [field.name, inputExamples[field.type]]))
      : undefined,
  }
}

export function exampleCode(base: string, id: DebugEndpoint, params: DebugParams) {
  const accept = debugAccept(id, params)
  const unbuffered = !!accept || (id === 'run' && params.stream)
  const sample = sampleParams(params.mode, params.inputFields)
  const example: DebugParams = {
    ...params,
    query: params.query.trim() ? params.query : sample.query,
    inputs: params.inputs ?? (params.query.trim() ? undefined : sample.inputs),
  }
  if (id === 'decide') {
    example.decision ??= 'reject'
    example.revision ||= '1'
    example.commandId ||= 'review-01'
    const error = debugInputError(id, {
      ...example, appId: example.appId || '1', runId: example.runId || '1', approvalId: example.approvalId || '1', mode: 'harness',
    })
    if (error) return { curl: '', node: '', error }
  }
  const error = id === 'run' && params.appId ? debugInputError(id, example) : ''
  if (error) return { curl: '', node: '', error }
  const { method, path, body } = debugRequest(id, example)
  const url = base + path.replace('{app_id}', '$AGENT_ID').replace('{run_id}', '$RUN_ID').replace('{approval_id}', '$APPROVAL_ID')
  const curlOptions = unbuffered ? '-N -i -sS' : id === 'run' ? '-i -sS' : '-sS'
  const parts = ['curl ' + curlOptions + ' "' + url + '"', '-H "Authorization: Bearer $FLOQEX_API_KEY"']
  const headers = ['    Authorization: authorization,']
  if (accept) {
    parts.push("-H 'Accept: " + accept + "'")
    headers.push('    Accept: "' + accept + '",')
  }
  if (body) {
    parts.push("-H 'Content-Type: application/json'", "-d '" + JSON.stringify(body).replace(/'/g, "'\\''") + "'")
    headers.push('    "Content-Type": "application/json",')
  }
  const target = JSON.stringify(url)
    .replace(/\$(AGENT_ID|RUN_ID|APPROVAL_ID)/g, '" + process.env.$1 + "')
    .replace(/ \+ ""$/, '')
  // A computed key preserves "__proto__" as data in JavaScript object literals, even in nested inputs.
  const literal = body && JSON.stringify(body, null, 2).replace(/^(\s*)"__proto__":/gm, '$1["__proto__"]:')
  const node = [
    'const url = ' + target,
    'const authorization = "Bearer " + process.env.FLOQEX_API_KEY',
    ...(literal ? ['const input = ' + literal] : []),
    'const response = await fetch(url, {',
    '  redirect: "error",',
    '  method: "' + method + '",', '  headers: {', ...headers, '  },',
    ...(literal ? ['  body: JSON.stringify(input),'] : []),
    '})',
    id === 'run' || (accept && id !== 'list') ? responseReader(id) : 'console.log(response.status, await response.json())',
  ].join('\n')
  return { curl: parts.join(' \\\n  '), node, error }
}

// Only initial submission may start polling after a 202. Reconnecting via
// GET or approving a tool always reads one response, even on another pause.
function responseReader(id: 'run' | 'result' | 'decide') {
  const start = id === 'run'
  const json = start ? submissionJSON : id === 'decide' ? approvalJSON : resultJSON
  const expected = start ? '' : 'const expectedRunId = url.split("/").at(' + (id === 'decide' ? '-3' : '-1') + ')\n'
  return String.raw`${expected}let conversationId${start ? ' = input.conversation_id' : ''}
function checkConversation(data) {
  const id = data?.conversation_id
  if (id === undefined && conversationId === undefined) return
  if (typeof id !== "string" || !/^[1-9]\d*$/.test(id) || (conversationId && id !== conversationId)) {
    throw new Error("会话 ID 不匹配")
  }
  conversationId = id
}

function waitingApproval(data) {
  if (data?.status !== "waiting_approval" || "answer" in data || "error_code" in data ||
    typeof data.run_id !== "string" || !/^[1-9]\d*$/.test(data.run_id) || !data.conversation_id) {
    throw new Error("无效的待审批响应")
  }
  checkConversation(data)
  return data
}

function runFailure(data, fallback) {
  const details = [data?.error_code, data?.tool_name, data?.error_message]
  return new Error(details.filter(Boolean).join(" · ") || fallback || "运行失败")
}
${start ? asyncReader : ''}
async function readRun(response) {
  const type = response.headers.get("content-type") || ""
  if (type.split(";")[0].trim().toLowerCase() !== "text/event-stream") {
    const json = await response.json()
${json}
  }
  if (response.status !== 200) throw new Error("HTTP " + response.status)

  let buffer = ""
  let runId
  let completedSteps = 0
  for await (const chunk of response.body.pipeThrough(new TextDecoderStream())) {
    const blocks = (buffer + chunk).split(/\r?\n\r?\n/)
    buffer = blocks.pop()
    for (const block of blocks) {
      const payload = block.split(/\r?\n/)
        .filter(line => line.startsWith("data:"))
        .map(line => line.slice(5)).join("\n")
      if (!payload) continue
      const { type, data } = JSON.parse(payload)
      if (type === "run.started") {
        if (runId || !data?.run_id${start ? '' : ' || data.run_id !== expectedRunId'}) throw new Error("运行 ID 不匹配")
        runId = data.run_id
        checkConversation(data)
      } else if (type === "run.progress") {
        if (!runId || data?.run_id !== runId) throw new Error("运行 ID 不匹配")
        const count = data.completed_steps
        if (!Number.isSafeInteger(count) || count <= 0 || count < completedSteps) throw new Error("无效的步骤数")
        completedSteps = count
        console.error("已完成 " + count + " 步")
      } else if (type === "message.delta" && runId) {
        process.stdout.write(data.text)
      }
      if (type === "run.failed" || type === "run.completed" || type === "run.waiting_approval") {
        if (!runId || data.run_id !== runId) throw new Error("运行 ID 不匹配")
        if (type === "run.failed") throw runFailure(data)
        if (type === "run.waiting_approval") return waitingApproval(data)
        if (data.status !== "succeeded") throw new Error("运行未成功")
        return data
      }
    }
  }
  throw new Error("响应流中断，未收到最终结果")
}

const result = await readRun(response)
checkConversation(result)
if (result?.status === "waiting_approval") {
  console.log("等待审批，运行 ID", result.run_id)
  if (result.approvals?.length) {
    for (const item of result.approvals) {
      console.log(item.tool_name, item.effect, "审批 ID", item.approval_id, "版本", item.revision)
      console.log(item.can_approve ? "核对后提交审批决定" : "请工作空间管理员在「待我审批」中处理")
    }
  } else {
    console.log("请核对原 Key 的 runs:approve 权限，或前往「MCP 工具 → 待我审批」")
  }
  console.log("会话 ID", conversationId)
${start ? '' : id === 'decide' ? approvalReceipt : pendingReceipt}} else if (result?.status !== "succeeded" || typeof result.answer !== "string" || !result.answer.trim()) {
  throw new Error("未获取到回答")
} else {
  if (conversationId) console.log("\n会话 ID", conversationId)
  console.log("\n最终回答", result.answer)
}
`
}

const asyncReader = String.raw`
async function readAsyncResult(runId) {
  if (typeof runId !== "string" || !/^[1-9]\d*$/.test(runId)) throw new Error("缺少有效运行 ID")
  console.log("已受理，运行 ID", runId)
  // 使用相同的 Key 查询结果，需要 runs:read 权限。
  for (let attempt = 0; attempt < 150; attempt++) {
    if (attempt) await new Promise(resolve => setTimeout(resolve, 2000))
    const res = await fetch(url + "/" + runId, {
      headers: { Authorization: authorization }, redirect: "error"
    })
    const { status, message, data } = await res.json()
    if (res.status !== 200 || status !== 0) throw new Error(message || "HTTP " + res.status)
    if (data?.run_id !== runId) throw new Error("运行 ID 不匹配")
    checkConversation(data)
    if (data.status === "queued" || data.status === "running") continue
    if (data.status === "waiting_approval") return waitingApproval(data)
    if (data.status !== "succeeded") throw runFailure(data)
    return data
  }
  throw new Error("等待超时，请稍后使用原运行 ID 查询")
}
`
const submissionJSON = `    if (response.status === 202 && json.status === 0) {
      if (!json.data?.status || "answer" in json.data) throw new Error("无效的异步回执")
      if (json.data.status === "waiting_approval") return waitingApproval(json.data)
      checkConversation(json.data)
      return readAsyncResult(json.data.run_id)
    }
    if (response.status !== 200 || json.status !== 0) throw runFailure(json.data, json.message || "HTTP " + response.status)
    if (json.data?.status === "waiting_approval") throw new Error("待审批应返回 HTTP 202")
    return json.data`

const resumeJSON = `    if (response.status !== 200 || json.status !== 0) throw runFailure(json.data, json.message || "HTTP " + response.status)
    if (json.data?.run_id !== expectedRunId) throw new Error("运行 ID 不匹配")`
const approvalJSON = `${resumeJSON}
    if (json.data.approval_id !== url.split("/").at(-1) || json.data.status !== "approved") throw new Error("审批回执不匹配")
    return json.data`
const resultJSON = `${resumeJSON}
    if (json.data.status === "waiting_approval") return waitingApproval(json.data)
    if (!["queued", "running", "succeeded"].includes(json.data.status)) throw runFailure(json.data)
    return json.data`
const approvalReceipt = `} else if (result?.status === "approved") {
  console.log("已批准，请用原运行 ID 查询结果", result.run_id)
`
const pendingReceipt = `} else if (result?.status === "queued" || result?.status === "running") {
  console.log("运行尚未完成", result.run_id)
`
