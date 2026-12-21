import { api, type ApiResponse } from './client'

export const apiScopes = [
  { value: 'agents:read', label: '列出授权智能体' },
  { value: 'agents:run', label: '调用智能体' },
  { value: 'runs:read', label: '查询本 Key 的运行记录' },
] as const

export interface ApiResponseSettings {
  stream?: boolean
  async?: boolean
}

// Always replace both flags when switching modes, including the legacy default.
const responseModes = {
  sync: { value: 'sync', label: '非流式 · 同步', flags: { stream: false, async: false } },
  async: { value: 'async', label: '非流式 · 异步', flags: { stream: false, async: true } },
  sse: { value: 'sse', label: '流式 · SSE', flags: { stream: true, async: false } },
} as const

export const apiResponseOptions = Object.values(responseModes)

export function apiResponseMode(settings?: ApiResponseSettings) {
  if (settings?.stream) return responseModes.sse
  return settings?.async ? responseModes.async : responseModes.sync
}

export function sameResponseMode(saved: ApiResponseSettings | undefined, draft: ApiResponseSettings | undefined) {
  return (saved?.stream ?? false) === (draft?.stream ?? false) && (saved?.async ?? false) === (draft?.async ?? false)
}

const inputTypes = ['string', 'int', 'float', 'bool', 'array', 'object'] as const

export interface WorkflowInputField {
  name: string
  type: typeof inputTypes[number]
  required: boolean
  has_default?: boolean
}

export interface ReleasedAgent extends ApiResponseSettings {
  id: string
  name: string
  mode: 'workflow' | 'harness'
  input_fields?: WorkflowInputField[]
}

export interface KeyInput {
  name: string
  scopes: string[]
  app_ids: string[]
  enabled: boolean
}

export interface ApiKey extends KeyInput {
  id: string
  masked_key: string
  issuer_valid: boolean
  revision: number
  created_at: string
  last_used_at?: string | null
}

export interface KeyCatalog {
  can_manage: boolean
  external_api_base_url?: string
  apps: ReleasedAgent[]
  keys: ApiKey[]
}

// Only used by the external API explorer. Session-authenticated requests stay on the client API.
export function documentationBaseURL(configured: string | undefined, origin: string, clientBase = api.defaults.baseURL ?? '/api') {
  try {
    const url = configured === undefined || configured === ''
      ? new URL(clientBase.replace(/\/+$/, '') + '/v1/external', origin)
      : new URL(configured)
    // The example expands shell variables inside double quotes. Never interpolate shell syntax from a URL.
    if (!/^https?:$/.test(url.protocol) || url.username || url.password || /["$\x60\\?#]/.test(url.href) ||
      !url.pathname.endsWith('/v1/external')) return ''
    return url.href
  } catch {
    return ''
  }
}

const options = { timeout: 30000, skipSuccessToast: true, skipErrorToast: true }
const isID = (id: unknown) => typeof id === 'string' && /^[1-9]\d*$/.test(id)
const mismatch = '未能核对 API Key 信息，请重新加载'

function dataOf<T>(body: ApiResponse<T>) {
  if (body?.status !== 0) throw new Error(mismatch)
  return body.data
}

function checkedAgent(app: ReleasedAgent): ReleasedAgent {
  if (!app || !isID(app.id) || typeof app.name !== 'string' || !['workflow', 'harness'].includes(app.mode)) {
    throw new Error(mismatch)
  }
  const agent: ReleasedAgent = { id: app.id, name: app.name, mode: app.mode }
  for (const flag of ['stream', 'async'] as const) {
    if (app[flag] === undefined) continue
    if (typeof app[flag] !== 'boolean') throw new Error(mismatch)
    agent[flag] = app[flag]
  }
  if (agent.stream && agent.async) throw new Error(mismatch)
  if (app.input_fields === undefined) return agent
  if (!Array.isArray(app.input_fields) || (app.mode !== 'workflow' && app.input_fields.length)) throw new Error(mismatch)
  const names = new Set(['text', 'conversation_id'])
  agent.input_fields = app.input_fields.map(field => {
    if (!field || typeof field.name !== 'string' || !field.name.trim() || /\p{Cc}/u.test(field.name) ||
      names.has(field.name) || !inputTypes.includes(field.type) || typeof field.required !== 'boolean' ||
      (field.has_default !== undefined && typeof field.has_default !== 'boolean')) throw new Error(mismatch)
    names.add(field.name)
    // Only expose the presence of a published default to the explorer.
    const result: WorkflowInputField = { name: field.name, type: field.type, required: field.required }
    if (field.has_default !== undefined) result.has_default = field.has_default
    return result
  })
  return agent
}

function checkedKey(row: ApiKey) {
  if (!row || !isID(row.id) || 'secret' in row || typeof row.masked_key !== 'string' || !row.masked_key ||
    /^flq_[\w-]{43}$/.test(row.masked_key) ||
    typeof row.name !== 'string' || typeof row.enabled !== 'boolean' || typeof row.issuer_valid !== 'boolean' ||
    !Number.isSafeInteger(row.revision) || row.revision < 1 || !Array.isArray(row.scopes) || !row.scopes.length ||
    row.scopes.some(scope => !apiScopes.some(item => item.value === scope)) ||
    !Array.isArray(row.app_ids) || !row.app_ids.length || !row.app_ids.every(isID)) throw new Error(mismatch)
  return row
}

export function sameGrants(a: string[], b: string[]) {
  const selected = new Set(a)
  return a.length === b.length && selected.size === b.length && new Set(b).size === b.length && b.every(id => selected.has(id))
}

export function keyInputError({ name, scopes, app_ids }: KeyInput) {
  const title = name.trim()
  if (!title || Array.from(title).length > 64 || /\p{Cc}/u.test(title)) return '请输入 1 到 64 个字符的名称，不含控制字符。'
  if (!scopes.length) return '请至少选择一项接口权限。'
  if (!app_ids.length) return '请至少选择一个已发布的智能体。'
  return ''
}

function fields({ name, enabled, scopes, app_ids }: KeyInput): KeyInput {
  return { name: name.trim(), enabled, scopes, app_ids }
}

function checkedSave(row: ApiKey, input: KeyInput, previous?: ApiKey) {
  checkedKey(row)
  if ((previous && (row.id !== previous.id || row.revision !== previous.revision + 1)) ||
    row.enabled !== input.enabled || row.name !== input.name.trim() ||
    !sameGrants(input.scopes, row.scopes) || !sameGrants(input.app_ids, row.app_ids)) throw new Error(mismatch)
  return row
}

export function apiKeys(workspaceId: string) {
  const base = '/v1/workspace/' + encodeURIComponent(workspaceId) + '/api-keys'
  const path = (row: ApiKey) => base + '/' + encodeURIComponent(row.id)
  return {
    async list(signal: AbortSignal): Promise<KeyCatalog> {
      const result = await api.get<ApiResponse<KeyCatalog>>(base, { ...options, signal })
      const data = dataOf(result.data)
      const apps = data?.apps ?? []
      if (typeof data?.can_manage !== 'boolean' || !Array.isArray(apps)) throw new Error(mismatch)
      return {
        can_manage: data.can_manage, apps: apps.map(checkedAgent), keys: data.can_manage ? (data.keys ?? []).map(checkedKey) : [],
        external_api_base_url: data.external_api_base_url,
      }
    },
    async create(input: KeyInput) {
      const result = await api.post<ApiResponse<{ key: ApiKey; secret: string }>>(base, fields(input), options)
      const { key, secret } = dataOf(result.data)
      if (typeof secret !== 'string' || !secret || key?.masked_key === secret) throw new Error(mismatch)
      return { key: checkedSave(key, input), secret }
    },
    async update(row: ApiKey, input: KeyInput) {
      const result = await api.put<ApiResponse<ApiKey>>(path(row), { ...fields(input), revision: row.revision }, options)
      return checkedSave(dataOf(result.data), input, row)
    },
    async revoke(row: ApiKey) {
      const result = await api.delete<ApiResponse>(path(row), { ...options, params: { revision: row.revision } })
      dataOf(result.data)
    },
  }
}
