import { debugInputError, debugRequest, type DebugEndpoint, type DebugParams } from '@/api/apiDebug'
import { keyGrantError, scopesForApp, type ApiKey, type ReleasedAgent, type WorkflowInputField } from '@/api/apiManagement'

export const emptyParams: DebugParams = { appId: '', query: '', conversationId: '', requestId: '', runId: '' }

export const operations = [
  { id: 'run', title: '调用智能体', scope: 'agents:run', summary: '调用工作流或 Harness 智能体，按发布配置同步、异步或流式返回。' },
  { id: 'list', title: '列出智能体', scope: 'agents:read', summary: '仅列出当前 API Key 拥有 agents:read 权限的已发布智能体。' },
  { id: 'result', title: '查询运行记录', scope: 'runs:read', summary: '使用原 API Key 和运行 ID 查询异步结果，或回查 Harness 的历史记录。' },
] as const
export type Operation = typeof operations[number]

function usableKey(key: ApiKey) {
  return key.enabled === true && key.issuer_valid === true && !keyGrantError(key)
}

function grantedApps(apps: ReleasedAgent[], key: ApiKey, scope: string) {
  if (key.app_scopes) return apps.filter(app => scopesForApp(key, app.id).includes(scope))
  if (!key.scopes.includes(scope)) return []
  if (key.all_apps === true) return apps
  // A workflow may have older asynchronous runs even after being republished.
  const selected = new Set(key.app_ids)
  return apps.filter(app => selected.has(app.id))
}

export function agentsFor(id: DebugEndpoint, apps: ReleasedAgent[], key?: ApiKey) {
  if (id === 'list') return []
  if (!key) return apps
  const operation = operations.find(op => op.id === id)
  return operation && usableKey(key) ? grantedApps(apps, key, operation.scope) : []
}

export function operationsFor(apps: ReleasedAgent[], key?: ApiKey) {
  if (!key) return operations
  if (!usableKey(key)) return []
  // The list operation needs no selected agent and may return an empty catalog.
  const rows = key.app_scopes ? Object.values(key.app_scopes) : [key.scopes]
  return operations.filter(op => op.id === 'list'
    ? rows.some(scopes => scopes.includes(op.scope))
    : grantedApps(apps, key, op.scope).length > 0)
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
  const stream = id === 'run' && params.stream
  const sample = sampleParams(params.mode, params.inputFields)
  const example = {
    ...params,
    query: params.query.trim() ? params.query : sample.query,
    inputs: params.inputs ?? (params.query.trim() ? undefined : sample.inputs),
  }
  const error = id === 'run' && params.appId ? debugInputError(id, example) : ''
  if (error) return { curl: '', node: '', error }
  const { method, path, body } = debugRequest(id, example)
  const url = base + path.replace('{app_id}', '$AGENT_ID').replace('{run_id}', '$RUN_ID')
  const curlOptions = stream ? '-N -i -sS' : id === 'run' ? '-i -sS' : '-sS'
  const parts = ['curl ' + curlOptions + ' "' + url + '"', '-H "Authorization: Bearer $FLOQEX_API_KEY"']
  const headers = ['    Authorization: authorization,']
  if (body) {
    parts.push("-H 'Content-Type: application/json'", "-d '" + JSON.stringify(body).replace(/'/g, "'\\''") + "'")
    headers.push('    "Content-Type": "application/json",')
  }
  const target = JSON.stringify(url)
    .replace('$AGENT_ID', '" + process.env.AGENT_ID + "')
    .replace('$RUN_ID"', '" + process.env.RUN_ID')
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
    id === 'run' ? runReader : 'console.log(response.status, await response.json())',
  ].join('\n')
  return { curl: parts.join(' \\\n  '), node, error }
}

const runReader = String.raw`let conversationId = input.conversation_id
function checkConversation(data) {
  const id = data?.conversation_id
  if (id === undefined && conversationId === undefined) return
  if (typeof id !== "string" || !/^[1-9]\d*$/.test(id) || (conversationId && id !== conversationId)) {
    throw new Error("会话 ID 不匹配")
  }
  conversationId = id
}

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
    if (data.status !== "succeeded") throw new Error(data.error_code || "运行失败")
    return data
  }
  throw new Error("等待超时，请稍后使用原运行 ID 查询")
}

async function readRun(response) {
  const type = response.headers.get("content-type") || ""
  if (type.split(";")[0].trim().toLowerCase() !== "text/event-stream") {
    const json = await response.json()
    if (response.status === 202 && json.status === 0) {
      if (!json.data?.status || "answer" in json.data) throw new Error("无效的异步回执")
      checkConversation(json.data)
      return readAsyncResult(json.data.run_id)
    }
    if (response.status !== 200 || json.status !== 0) throw new Error(json.message || "HTTP " + response.status)
    return json.data
  }
  if (response.status !== 200) throw new Error("HTTP " + response.status)

  let buffer = ""
  let runId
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
        runId = data.run_id
        checkConversation(data)
      }
      if (type === "message.delta") process.stdout.write(data.text)
      if (type === "run.failed") throw new Error(data.error_code)
      if (type === "run.completed") {
        if (!runId || data.run_id !== runId) throw new Error("运行 ID 不匹配")
        return data
      }
    }
  }
  throw new Error("响应流中断，未收到最终结果")
}

const result = await readRun(response)
checkConversation(result)
if (result?.status !== "succeeded" || typeof result.answer !== "string" || !result.answer.trim()) {
  throw new Error("未获取到回答")
}
if (conversationId) console.log("\n会话 ID", conversationId)
console.log("\n最终回答", result.answer)`
