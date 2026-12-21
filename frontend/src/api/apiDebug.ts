export type DebugEndpoint = 'workflow' | 'harness' | 'result' | 'list'

export interface DebugParams {
  appId: string
  query: string
  conversationId: string
  requestId: string
  runId: string
}

export interface DebugResponse {
  httpStatus: number
  elapsedMs: number
  text: string
  outcome: 'success' | 'pending' | 'failed'
  runId?: string
  conversationId?: string
  status?: string
}

const utf8 = new TextEncoder()
const isID = (id: unknown): id is string => typeof id === 'string' && /^[1-9]\d{0,18}$/.test(id) &&
  (id.length < 19 || id <= '9223372036854775807')

export function debugKeyError(secret: string): string {
  const key = secret.trim()
  if (!key) return '请填写 API Key。'
  return /^flq_[\w-]{43}$/.test(key) ? '' : '请填写以 flq_ 开头的完整 API Key，无需添加 Bearer。'
}

export function debugRequest(endpoint: DebugEndpoint, params: DebugParams): {
  method: 'GET' | 'POST'
  path: string
  body?: Record<string, string>
} {
  if (endpoint === 'list') return { method: 'GET', path: '/agents' }
  const app = params.appId.trim()
  const path = '/agents/' + (isID(app) ? app : '{app_id}') + '/runs'
  if (endpoint === 'result') {
    const run = params.runId.trim()
    return { method: 'GET', path: path + '/' + (isID(run) ? run : '{run_id}') }
  }
  const body: Record<string, string> = { query: params.query }
  if (endpoint === 'workflow' && params.conversationId.trim()) body.conversation_id = params.conversationId.trim()
  if (endpoint === 'harness' && params.requestId.trim()) body.request_id = params.requestId.trim()
  return { method: 'POST', path, body }
}

export function debugInputError(endpoint: DebugEndpoint, params: DebugParams): string {
  if (endpoint === 'list') return ''
  if (!isID(params.appId.trim())) return '请选择已发布的智能体。'
  if (endpoint === 'result') return isID(params.runId.trim()) ? '' : '请填写有效的数字任务 ID（run_id）。'
  if (!params.query.trim()) return '请填写问题（query）。'
  if (params.query.includes('\0') || utf8.encode(params.query).length > 32 * 1024) {
    return '问题（query）不能包含空字符，最多 32 KiB。'
  }
  const { body } = debugRequest(endpoint, params)
  if (body?.conversation_id && !isID(body.conversation_id)) return '会话 ID（conversation_id）应为正整数字符串。'
  if (body?.request_id && (body.request_id.includes('\0') || utf8.encode(body.request_id).length > 128)) {
    return '请求标识（request_id）不能包含空字符，最多 128 字节。'
  }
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

function parseResponse(
  endpoint: DebugEndpoint, runId: string, httpStatus: number, elapsedMs: number, raw: string, key: string,
): DebugResponse {
  const redact = (text: string) => text.split(key).join('[已隐藏 API Key]')
  const result: DebugResponse = { httpStatus, elapsedMs, text: redact(raw), outcome: 'failed' }
  let envelope: { status?: unknown; data?: Record<string, unknown> } | null
  try {
    envelope = JSON.parse(raw)
    result.text = redact(JSON.stringify(envelope, null, 2))
  } catch {
    // An upstream proxy may return plain text or HTML, even with HTTP 200.
    return result
  }
  if (httpStatus !== (endpoint === 'harness' ? 202 : 200) || envelope?.status !== 0 || !envelope.data) return result
  const data = envelope.data
  if (endpoint === 'list') {
    if (Array.isArray(data.agents)) result.outcome = 'success'
    return result
  }

  if (typeof data.status !== 'string' || (endpoint === 'result' && data.run_id !== runId)) return result
  result.status = redact(data.status)
  if (endpoint === 'workflow') {
    // Workflow run IDs are UUIDs. Only Harness run IDs can be polled.
    if (typeof data.run_id !== 'string' || !data.run_id || !isID(data.conversation_id)) return result
    result.runId = redact(data.run_id)
    result.conversationId = data.conversation_id
  } else {
    if (!isID(data.run_id)) return result
    result.runId = data.run_id
    // A repeated submission may already say "succeeded" but still requires
    // a separate authorized result request to retrieve the final answer.
    if (data.status === 'queued' || data.status === 'running' || (endpoint === 'harness' && data.status === 'succeeded')) {
      result.outcome = 'pending'
      return result
    }
  }
  if (data.status === 'succeeded' && typeof data.answer === 'string' && data.answer) result.outcome = 'success'
  return result
}

export async function sendDebug(
  base: string, endpoint: DebugEndpoint, params: DebugParams, secret: string, signal: AbortSignal,
): Promise<DebugResponse> {
  const error = debugKeyError(secret) || debugInputError(endpoint, params)
  if (error) throw new Error(error)
  const key = secret.trim()
  const runId = params.runId.trim()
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
    const raw = await response.text()
    signal.throwIfAborted()
    return parseResponse(endpoint, runId, response.status, Math.round(performance.now() - start), raw, key)
  } catch {
    if (signal.aborted) throw new DOMException('请求已取消。', 'AbortError')
    throw new Error('无法读取响应，请检查网络、服务器地址和跨域配置。')
  }
}
