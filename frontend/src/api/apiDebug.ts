import type { ApiResponseSettings, ReleasedAgent, WorkflowInputField } from './apiManagement'
import { streamEvents } from './sse'

export type DebugEndpoint = 'run' | 'result' | 'list'

export interface DebugParams extends ApiResponseSettings {
  appId: string
  query: string
  conversationId: string
  requestId: string
  runId: string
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
}

const utf8 = new TextEncoder()
const isID = (id: unknown): id is string => typeof id === 'string' && /^[1-9]\d{0,18}$/.test(id) &&
  (id.length < 19 || id <= '9223372036854775807')

export function debugKeyError(secret: string): string {
  const key = secret.trim()
  if (!key) return '请填写 API Key。'
  return /^flq_[\w-]{43}$/.test(key) ? '' : '请填写以 flq_ 开头的完整 API Key，无需添加 Bearer。'
}

interface DebugBody {
  query: string
  conversation_id?: string
  request_id?: string
  inputs?: Record<string, unknown>
}

const formats = {
  string: '不含空字符的文本', int: '安全整数', float: '有限数字',
  bool: 'true 或 false', array: 'JSON 数组', object: 'JSON 对象',
}
const unsafeNumber = Symbol('unsafe JSON number')

function parseValue(type: WorkflowInputField['type'], raw: string): unknown {
  if (type === 'string') return raw.includes('\0') ? undefined : raw
  if (type === 'int' && !/^-?(0|[1-9]\d*)$/.test(raw.trim())) return undefined
  try {
    const value: unknown = JSON.parse(raw.trim())
    if (type === 'int' && Number.isSafeInteger(value)) return value
    if (type === 'float' && Number.isFinite(value)) return value
    if (type === 'bool' && typeof value === 'boolean') return value
    if ((type === 'array' && Array.isArray(value)) ||
      (type === 'object' && value !== null && typeof value === 'object' && !Array.isArray(value))) {
      // Check every nested number before JSON would silently turn Infinity
      // into null. The same pass catches excessive nesting in request examples.
      let unsafe = false
      JSON.stringify({ inputs: { value } }, (_, item: unknown) => {
        if (typeof item === 'number' && (!Number.isFinite(item) || (Number.isInteger(item) && !Number.isSafeInteger(item)))) {
          unsafe = true
        }
        return item
      })
      return unsafe ? unsafeNumber : value
    }
  } catch {
    return undefined
  }
}

function requestBody(params: DebugParams) {
  const body: DebugBody = { query: params.query }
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
    const value = parseValue(type, raw)
    if (value === undefined) error ||= '参数「' + name + '」应为' + formats[type] + '。'
    else if (value === unsafeNumber) error ||= '参数「' + name + '」中的数字超出安全范围，请将超长 ID 写成字符串。'
    else values.set(name, value)
  }
  for (const name of drafts.keys()) error ||= '当前工作流不接受参数「' + name + '」。'
  if (values.size) body.inputs = Object.fromEntries(values)
  return { body, error }
}

export function debugRequest(endpoint: DebugEndpoint, params: DebugParams): {
  method: 'GET' | 'POST'
  path: string
  body?: DebugBody
} {
  if (endpoint === 'list') return { method: 'GET', path: '/agents' }
  const app = params.appId.trim()
  const path = '/agents/' + (isID(app) ? app : '{app_id}') + '/runs'
  if (endpoint === 'result') {
    const run = params.runId.trim()
    return { method: 'GET', path: path + '/' + (isID(run) ? run : '{run_id}') }
  }
  return { method: 'POST', path, body: requestBody(params).body }
}

export function debugInputError(endpoint: DebugEndpoint, params: DebugParams): string {
  if (endpoint === 'list') return ''
  if (!isID(params.appId.trim())) return '请选择已发布的智能体。'
  if (endpoint === 'result') return isID(params.runId.trim()) ? '' : '请填写有效的数字运行 ID（run_id）。'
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

function succeeded(data: RunData) {
  return data.status === 'succeeded' && typeof data.answer === 'string' && !!data.answer.trim()
}

const redact = (text: string, key: string) => text.split(key).join('[已隐藏 API Key]')
const receiptStatuses = new Set(['queued', 'running', 'succeeded', 'failed', 'canceled', 'paused', 'waiting_approval', 'needs_reconciliation'])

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
  if ((!receipt && httpStatus !== 200) || envelope?.status !== 0 || !envelope.data) return result
  const data = envelope.data
  if (endpoint === 'list') {
    if (Array.isArray(data.agents)) result.outcome = 'success'
    return result
  }
  const ids = runIDs(data, key, params, receipt ? 'receipt' : endpoint === 'result' ? 'result' : 'live')
  if (!ids || typeof data.status !== 'string') return result
  if (receipt) {
    // Even a replay reporting "succeeded" is only a receipt. The answer
    // must come from a separate request authenticated with runs:read.
    if (!receiptStatuses.has(data.status) || 'answer' in data) return result
    result.outcome = 'pending'
  } else if (succeeded(data)) {
    result.outcome = 'success'
  } else if (endpoint === 'result' && (data.status === 'queued' || data.status === 'running')) {
    result.outcome = 'pending'
  }
  return { ...result, ...ids, status: redact(data.status, key) }
}

type StreamFrame = { type: string; data?: RunData }
type Progress = (response: DebugResponse) => void

async function readRunStream(
  response: Response, params: DebugParams, start: number, key: string, signal: AbortSignal, onProgress?: Progress,
): Promise<DebugResponse> {
  let ids: RunIDs | undefined
  let visible = ''
  let tail = ''
  function snapshot(outcome: DebugResponse['outcome'], text: string): DebugResponse {
    return {
      ...ids, httpStatus: response.status, stream: true, elapsedMs: Math.round(performance.now() - start),
      text, outcome, status: outcome === 'pending' ? 'running' : outcome === 'success' ? 'succeeded' : 'failed',
    }
  }
  const interrupted = () => snapshot('failed', '响应流中断或格式异常，未收到匹配的最终结果。')
  if (!response.body) return interrupted()
  try {
    for await (const event of streamEvents<StreamFrame>(response.body)) {
      signal.throwIfAborted()
      const { type, data } = event
      if (type === 'run.failed' || type === 'error') {
        return snapshot('failed', redact(JSON.stringify(event, null, 2), key))
      }
      if (!data || response.status !== 200) break
      if (type === 'run.started' && !ids) {
        ids = runIDs(data, key, params)
        if (!ids) break
      } else if (!ids || (data.run_id !== undefined && data.run_id !== ids.runId)) {
        break
      } else if (type === 'message.delta' && typeof data.text === 'string') {
        // Never show a prefix of the credential while it might still be
        // completed by the next delta. Only retain the ambiguous suffix.
        const chunk = redact(tail + data.text, key)
        let n = Math.min(key.length - 1, chunk.length)
        while (n && !chunk.endsWith(key.slice(0, n))) n--
        tail = chunk.slice(chunk.length - n)
        visible += chunk.slice(0, chunk.length - n)
      } else if (type === 'run.completed') {
        if (data.run_id !== ids.runId || data.conversation_id !== ids.conversationId) break
        return snapshot(succeeded(data) ? 'success' : 'failed', redact(JSON.stringify(event, null, 2), key))
      } else {
        break
      }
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
    if (endpoint === 'run' && mediaType === 'text/event-stream') {
      return await readRunStream(response, params, start, key, signal, onProgress)
    }
    const raw = await response.text()
    signal.throwIfAborted()
    return parseResponse(endpoint, params, response.status, Math.round(performance.now() - start), raw, key)
  } catch {
    if (signal.aborted) throw new DOMException('请求已取消。', 'AbortError')
    throw new Error('无法读取响应，请检查网络、服务器地址和跨域配置。')
  }
}
