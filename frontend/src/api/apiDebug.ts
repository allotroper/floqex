import { parseValue } from './workflowValue'
import type { ApiResponseSettings, ReleasedAgent, WorkflowInputField } from './apiManagement'
import { streamEvents } from './sse'

export type DebugEndpoint = 'run' | 'result' | 'list' | 'decide'

export interface PendingApproval {
  approval_id: string
  revision: number
  tool_name: string
  effect: 'read' | 'write'
  policy: 'confirm' | 'admin'
  argument_keys: string[]
  expires_at: number
  can_approve: boolean
}

export interface DebugParams extends ApiResponseSettings {
  appId: string
  query: string
  conversationId: string
  requestId: string
  runId: string
  resumeStream?: boolean
  approvalId?: string
  revision?: string
  commandId?: string
  decision?: 'approve' | 'reject'
  toolName?: string
  mode?: ReleasedAgent['mode']
  inputFields?: WorkflowInputField[]
  inputs?: Record<string, string>
}

export interface DebugResponse {
  httpStatus: number
  elapsedMs: number
  text: string
  outcome: 'success' | 'pending' | 'failed'
  runId?: string
  conversationId?: string
  status?: string
  stream?: boolean
  completedSteps?: number
  answer?: string
  events?: string
  interrupted?: boolean
  approvals?: PendingApproval[]
  mcpError?: { message: string; toolName?: string; httpStatus?: number; rpcCode?: number }
}

const utf8 = new TextEncoder()
const isID = (id: unknown): id is string => typeof id === 'string' && /^[1-9]\d{0,18}$/.test(id) &&
  (id.length < 19 || id <= '9223372036854775807')

export function debugKeyError(secret: string): string {
  const key = secret.trim()
  if (!key) return '请填写 API Key。'
  return /^flq_[\w-]{43}$/.test(key) ? '' : '请填写以 flq_ 开头的完整 API Key，无需添加 Bearer。'
}

// Ask for progress when the run's own delivery mode permits SSE. The
// published snapshot still determines whether the server returns JSON.
export function debugAccept(id: DebugEndpoint, params: DebugParams): string | undefined {
  if (params.mode === 'workflow') return
  const resume = (id === 'decide' && params.decision === 'approve') || (id === 'result' && params.resumeStream)
  if (params.mode === 'harness' && (id === 'run' || resume)) return 'text/event-stream; progress=steps, application/json'
  if (resume) return 'text/event-stream, application/json'
}

interface RunBody {
  query: string
  conversation_id?: string
  request_id?: string
  inputs?: Record<string, unknown>
}

function requestBody(params: DebugParams) {
  const body: RunBody = { query: params.query }
  if (params.conversationId.trim()) body.conversation_id = params.conversationId.trim()
  if (params.requestId) body.request_id = params.requestId
  if (params.mode === 'harness') {
    return { body, error: params.inputs === undefined ? '' : 'Harness 智能体不接受工作流参数（inputs）。' }
  }
  // A field called "constructor" or "__proto__" is an ordinary JSON key.
  // Only read own entries and never assign user-defined names onto a prototype.
  const drafts = new Map(Object.entries(params.inputs ?? {}))
  const values = new Map<string, unknown>()
  const names = new Set(['text', 'conversation_id'])
  let error = ''
  for (const { name, type, required } of params.inputFields ?? []) {
    if (!name.trim() || /\p{Cc}/u.test(name) || names.has(name)) {
      error ||= '工作流参数「' + name + '」名称无效或重复。'
      continue
    }
    names.add(name)
    const raw = drafts.get(name)
    drafts.delete(name)
    if (raw !== undefined && typeof raw !== 'string') {
      error ||= '请检查参数「' + name + '」的值。'
      continue
    }
    if (raw === undefined || (type !== 'string' && !raw.trim())) {
      if (required) error ||= '请填写必填参数「' + name + '」。'
      continue
    }
    try {
      values.set(name, parseValue({ name, type }, raw))
    } catch (err) {
      error ||= (err as Error).message
    }
  }
  for (const name of drafts.keys()) error ||= '当前工作流不接受参数「' + name + '」。'
  if (values.size) body.inputs = Object.fromEntries(values)
  return { body, error }
}

interface DecisionBody {
  decision?: DebugParams['decision']
  command_id?: string
  expected_revision: number
}

interface DebugRequest {
  method: 'GET' | 'POST'
  path: string
  body?: RunBody | DecisionBody
}

export function debugRequest(endpoint: 'run', params: DebugParams): DebugRequest & { body: RunBody }
export function debugRequest(endpoint: DebugEndpoint, params: DebugParams): DebugRequest
export function debugRequest(endpoint: DebugEndpoint, params: DebugParams): DebugRequest {
  if (endpoint === 'list') return { method: 'GET', path: '/agents' }
  const app = params.appId.trim()
  const path = '/agents/' + (isID(app) ? app : '{app_id}') + '/runs'
  if (endpoint !== 'run') {
    const run = params.runId.trim()
    const resultPath = path + '/' + (isID(run) ? run : '{run_id}')
    if (endpoint === 'result') return { method: 'GET', path: resultPath }
    const approval = params.approvalId?.trim()
    return {
      method: 'POST', path: resultPath + '/approvals/' + (isID(approval) ? approval : '{approval_id}'),
      body: { decision: params.decision, command_id: params.commandId, expected_revision: Number(params.revision) },
    }
  }
  return { method: 'POST', path, body: requestBody(params).body }
}

export function debugInputError(endpoint: DebugEndpoint, params: DebugParams): string {
  if (endpoint === 'list') return ''
  if (!isID(params.appId.trim())) return '请选择已发布的智能体。'
  if (endpoint !== 'run') {
    if (!isID(params.runId.trim())) return '请填写有效的数字运行 ID（run_id）。'
    if (endpoint === 'result') return ''
    if (params.mode !== 'harness') return '仅 Harness 智能体支持 MCP 审批。'
    if (!isID(params.approvalId?.trim())) return '请填写有效的审批 ID（approval_id）。'
    if (!isID(params.revision) || !Number.isSafeInteger(Number(params.revision))) return '请填写待审批项的版本号（revision）。'
    if (params.decision !== 'approve' && params.decision !== 'reject') return '请选择批准或拒绝。'
    const command = params.commandId
    if (!command || /^\p{White_Space}|\p{White_Space}$|\0/u.test(command) || utf8.encode(command).length > 128) {
      return '命令标识（command_id）应为 1 到 128 字节，首尾不能有空白，且不能包含空字符。'
    }
    return ''
  }
  if (!params.query.trim()) return '请填写问题（query）。'
  if (params.query.includes('\0') || utf8.encode(params.query).length > 32 * 1024) {
    return '问题（query）不能包含空字符，最多 32 KiB。'
  }
  const { body, error } = requestBody(params)
  if (body.conversation_id && !isID(body.conversation_id)) return '会话 ID（conversation_id）应为正整数字符串。'
  // Match Go's Unicode whitespace rules without changing the idempotency key.
  const requestId = body.request_id
  if (requestId && (/^\p{White_Space}|\p{White_Space}$|\0/u.test(requestId) || utf8.encode(requestId).length > 128)) {
    return '请求标识（request_id）应为 1 到 128 字节，首尾不能有空白，且不能包含空字符。'
  }
  if (error) return error
  if (utf8.encode(JSON.stringify(body)).length > 128 * 1024) return 'JSON 请求体不能超过 128 KiB。'
  return ''
}

function requestURL(base: string, path: string): string {
  const invalid = new Error('请检查服务器地址和 API 前缀。')
  if (!/^https?:\/\/[^/]/i.test(base) || /[\\@?#\s]/.test(base)) throw invalid
  let url: URL
  try {
    url = new URL(base)
  } catch {
    throw invalid
  }
  if (url.username || url.password || !url.pathname.endsWith('/v1/external')) throw invalid
  return url.href + path
}

type RunData = Record<string, unknown>
type RunIDs = { runId: string; conversationId?: string }

function runIDs(data: RunData, key: string, request: DebugParams, kind: 'live' | 'receipt' | 'result' = 'live'): RunIDs | undefined {
  const id = data.run_id
  if (typeof id !== 'string' || !id.trim() || id.includes(key)) return
  // Only live workflow runs may have opaque IDs.
  if ((kind !== 'live' || request.mode === 'harness') && !isID(id)) return
  if (kind === 'result' && id !== request.runId.trim()) return
  // Old Harness runs may lack a conversation. A follow-up must always
  // echo the expected ID, including when querying its asynchronous result.
  const harness = request.mode === 'harness' || (kind === 'result' && !request.mode)
  const expected = kind === 'result' && !harness ? '' : request.conversationId.trim()
  if (expected && expected !== data.conversation_id) return
  if (harness && data.conversation_id === undefined) return { runId: id }
  if (!isID(data.conversation_id)) return
  return { runId: id, conversationId: data.conversation_id }
}

function succeeded(data: RunData): data is RunData & { answer: string } {
  return data.status === 'succeeded' && typeof data.answer === 'string' && !!data.answer.trim()
}

const redact = (text: string, key: string) => text.split(key).join('[已隐藏 API Key]')
const receiptStatuses = new Set(['queued', 'running', 'succeeded', 'failed', 'canceled', 'paused', 'needs_reconciliation'])

// Only promote details from a matching, terminal MCP failure. A queried run
// can fail even though the HTTP request that retrieved it succeeded.
function mcpError(data: RunData, key: string): DebugResponse['mcpError'] {
  const failed = data.status === 'failed' && (data.error_code === 'mcp_error' || data.error_code === 'mcp_unavailable')
  const uncertain = data.status === 'needs_reconciliation' && data.error_code === 'write_unconfirmed'
  if (!failed && !uncertain) return
  const { error_message, tool_name, mcp_http_status, mcp_rpc_code } = data
  if (typeof error_message !== 'string' || !error_message.trim()) return
  const detail: DebugResponse['mcpError'] = { message: redact(error_message, key) }
  if (typeof tool_name === 'string' && tool_name.trim()) detail.toolName = redact(tool_name, key)
  if (typeof mcp_http_status === 'number' && Number.isInteger(mcp_http_status) && mcp_http_status >= 100 && mcp_http_status < 600) {
    detail.httpStatus = mcp_http_status
  }
  if (typeof mcp_rpc_code === 'number' && Number.isSafeInteger(mcp_rpc_code)) detail.rpcCode = mcp_rpc_code
  return detail
}

function validApproval(data: RunData, params: DebugParams, key: string): data is RunData & { approvals?: PendingApproval[] } {
  if (params.mode === 'workflow' || data.status !== 'waiting_approval' || !isID(data.run_id) ||
    !isID(data.conversation_id) || 'answer' in data || 'error_code' in data) return false
  const items = data.approvals
  // A key without confirmation permission receives only the waiting receipt.
  return items === undefined || (Array.isArray(items) && items.every(validItem) &&
    new Set(items.map(i => i.approval_id)).size === items.length && !JSON.stringify(items).includes(key))
}

function validItem(item: PendingApproval) {
  return item && isID(item.approval_id) && Number.isSafeInteger(item.revision) && item.revision > 0 &&
    typeof item.tool_name === 'string' && !!item.tool_name.trim() && ['read', 'write'].includes(item.effect) &&
    ['admin', 'confirm'].includes(item.policy) && item.can_approve === (item.policy === 'confirm') &&
    Array.isArray(item.argument_keys) && item.argument_keys.every(k => typeof k === 'string') &&
    Number.isSafeInteger(item.expires_at) && item.expires_at > 0
}

function parseResponse(
  endpoint: DebugEndpoint, params: DebugParams, httpStatus: number, elapsedMs: number, raw: string, key: string,
): DebugResponse {
  const result: DebugResponse = { httpStatus, elapsedMs, text: redact(raw, key), outcome: 'failed', stream: false }
  let envelope: { status?: unknown; data?: RunData } | null
  try {
    envelope = JSON.parse(raw)
    result.text = redact(JSON.stringify(envelope, null, 2), key)
  } catch {
    // An upstream proxy may return plain text or HTML, even with HTTP 200.
    return result
  }
  const receipt = httpStatus === 202 && endpoint === 'run'
  if (!envelope?.data) return result
  const data = envelope.data
  if (endpoint === 'run' && httpStatus === 502 && typeof envelope.status === 'number' && envelope.status !== 0) {
    const ids = runIDs(data, key, params)
    const detail = ids && mcpError(data, key)
    if (detail && typeof data.status === 'string') return { ...result, ...ids, status: data.status, mcpError: detail }
  }
  if ((!receipt && httpStatus !== 200) || envelope.status !== 0) return result
  if (endpoint === 'list') {
    if (Array.isArray(data.agents)) result.outcome = 'success'
    return result
  }
  if (endpoint === 'decide') {
    if (data.run_id !== params.runId.trim() || JSON.stringify(data).includes(key)) return result
    const status = params.decision === 'approve' ? 'approved' : 'rejected'
    if (data.approval_id !== params.approvalId?.trim() || data.status !== status) return result
    return { ...result, outcome: 'success', runId: data.run_id, status }
  }
  const ids = runIDs(data, key, params, receipt ? 'receipt' : endpoint === 'result' ? 'result' : 'live')
  if (!ids || typeof data.status !== 'string') return result
  if (data.status === 'waiting_approval') {
    if ((!receipt && endpoint !== 'result') || !validApproval(data, params, key)) return result
    result.approvals = data.approvals
    result.outcome = 'pending'
  } else if (receipt) {
    // Even a replay reporting "succeeded" is only a receipt. The answer
    // must come from a separate request authenticated with runs:read.
    if (!receiptStatuses.has(data.status) || 'answer' in data) return result
    result.outcome = 'pending'
  } else if (succeeded(data)) {
    result.outcome = 'success'
  } else if (endpoint === 'result' && (data.status === 'queued' || data.status === 'running')) {
    result.outcome = 'pending'
  } else {
    result.mcpError = mcpError(data, key)
  }
  return { ...result, ...ids, status: redact(data.status, key) }
}

type StreamFrame = { type: string; data?: RunData }
type Progress = (response: DebugResponse) => void

function keyPrefixLength(text: string, key: string) {
  let n = Math.min(key.length - 1, text.length)
  while (n && !text.endsWith(key.slice(0, n))) n--
  return n
}

// Store a bounded trace separately from the preview. Mask across delta
// boundaries without moving ordinary text (e.g. a trailing "f") between events.
function streamTrace(key: string) {
  const frames: StreamFrame[] = []
  let remaining = 128 * 1024
  let deltas = ''
  const frame = (event: StreamFrame) => 'data: ' + redact(JSON.stringify(event), key) + '\n\n'
  return {
    record(event: StreamFrame) {
      if (remaining < 0) return
      remaining -= JSON.stringify(event).length + 8
      if (remaining < 0) return
      frames.push(event)
      if (event.type === 'message.delta') deltas += event.data?.text
    },
    finish(final: StreamFrame) {
      const clipped = remaining < 0
      let safe = deltas.split(key).join('*'.repeat(key.length))
      if (clipped) safe = safe.slice(0, safe.length - keyPrefixLength(safe, key))
      let offset = 0
      const lines = frames.map(event => {
        if (event.type !== 'message.delta' || typeof event.data?.text !== 'string') return frame(event)
        const end = offset + event.data.text.length
        const text = safe.slice(offset, end)
        offset = end
        return frame({ ...event, data: { ...event.data, text } })
      })
      if (clipped) lines.push(': 后续中间事件已省略\n\n')
      return lines.join('') + frame(final)
    },
  }
}

async function readRunStream(
  response: Response, params: DebugParams, resume: boolean, start: number, key: string, signal: AbortSignal, onProgress?: Progress,
): Promise<DebugResponse> {
  let ids: RunIDs | undefined
  let visible = ''
  let tail = ''
  let completedSteps = 0
  const trace = streamTrace(key)
  function snapshot(outcome: DebugResponse['outcome'], text: string): DebugResponse {
    return {
      ...ids, httpStatus: response.status, stream: true, elapsedMs: Math.round(performance.now() - start),
      completedSteps: completedSteps || undefined,
      text, outcome, status: outcome === 'pending' ? 'running' : outcome === 'success' ? 'succeeded' : 'failed',
    }
  }
  const interrupted = () => ({ ...snapshot('failed', '响应流中断或格式异常，未收到匹配的最终结果。'), interrupted: true })
  if (!response.body) return interrupted()
  try {
    for await (const { event } of streamEvents<StreamFrame>(response.body)) {
      signal.throwIfAborted()
      const { type, data } = event
      if (type === 'run.failed' || type === 'error') {
        if (resume && (!ids || data?.run_id !== ids.runId ||
          (data.conversation_id !== undefined && data.conversation_id !== ids.conversationId))) break
        const failed = snapshot('failed', redact(JSON.stringify(event, null, 2), key))
        if (type === 'run.failed' && ids && data?.run_id === ids.runId &&
          (data.conversation_id === undefined || data.conversation_id === ids.conversationId)) {
          failed.mcpError = mcpError(data, key)
          if (data.status === 'needs_reconciliation') failed.status = data.status
        }
        return failed
      }
      if (!data || response.status !== 200) break
      if (type === 'run.started' && !ids) {
        ids = runIDs(data, key, params, resume ? 'result' : 'live')
        if (!ids) break
      } else if (!ids || (data.run_id !== undefined && data.run_id !== ids.runId) ||
        (data.conversation_id !== undefined && data.conversation_id !== ids.conversationId)) {
        break
      } else if (type === 'run.progress' && params.mode === 'harness') {
        const count = data.completed_steps
        if (data.run_id !== ids.runId || typeof count !== 'number' || !Number.isSafeInteger(count) ||
          count <= 0 || count < completedSteps) break
        completedSteps = count
      } else if (type === 'message.delta' && typeof data.text === 'string') {
        // Never show a prefix of the credential while it might still be
        // completed by the next delta. Only retain the ambiguous suffix.
        const chunk = redact(tail + data.text, key)
        const n = keyPrefixLength(chunk, key)
        tail = chunk.slice(chunk.length - n)
        visible += chunk.slice(0, chunk.length - n)
      } else if (type === 'run.waiting_approval' || type === 'run.completed') {
        if (data.run_id !== ids.runId || data.conversation_id !== ids.conversationId) break
        const text = redact(JSON.stringify(event, null, 2), key)
        if (type === 'run.waiting_approval') {
          if (!validApproval(data, params, key)) break
          return { ...snapshot('pending', text), status: 'waiting_approval', approvals: data.approvals }
        }
        if (!succeeded(data)) return snapshot('failed', text)
        return { ...snapshot('success', text), answer: redact(data.answer, key), events: trace.finish(event) }
      } else {
        break
      }
      trace.record(event)
      onProgress?.(snapshot('pending', visible))
    }
  } catch {
    // Treat malformed frames, invalid UTF-8 and transport errors as incomplete.
  }
  signal.throwIfAborted()
  return interrupted()
}

export async function sendDebug(
  base: string, endpoint: DebugEndpoint, params: DebugParams, secret: string, signal: AbortSignal, onProgress?: Progress,
): Promise<DebugResponse> {
  const error = debugKeyError(secret) || debugInputError(endpoint, params)
  if (error) throw new Error(error)
  const key = secret.trim()
  const { method, path, body } = debugRequest(endpoint, params)
  const url = requestURL(base, path)
  const headers: Record<string, string> = { Authorization: 'Bearer ' + key }
  const accept = debugAccept(endpoint, params)
  if (accept) headers.Accept = accept
  if (body) headers['Content-Type'] = 'application/json'

  // Keep external credentials out of the session client's JWT interceptors.
  const start = performance.now()
  try {
    signal.throwIfAborted()
    const response = await fetch(url, {
      method, headers, signal, body: body && JSON.stringify(body),
      credentials: 'omit', cache: 'no-store', redirect: 'error', referrerPolicy: 'no-referrer',
    })
    signal.throwIfAborted()
    // The release can change after the catalog is loaded. The response's
    // media type, not the catalog hint, determines how to consume it.
    const mediaType = response.headers.get('content-type')?.split(';')[0].trim().toLowerCase()
    if (mediaType === 'text/event-stream') {
      if (endpoint !== 'run' && !accept) {
        void response.body?.cancel().catch(() => {})
        return { httpStatus: response.status, elapsedMs: Math.round(performance.now() - start),
          text: '预期返回 JSON，收到意外的 SSE 响应。', outcome: 'failed' }
      }
      return await readRunStream(response, params, endpoint !== 'run', start, key, signal, onProgress)
    }
    const raw = await response.text()
    signal.throwIfAborted()
    return parseResponse(endpoint, params, response.status, Math.round(performance.now() - start), raw, key)
  } catch {
    if (signal.aborted) throw new DOMException('请求已取消。', 'AbortError')
    throw new Error('无法读取响应，请检查网络、服务器地址和跨域配置。')
  }
}
