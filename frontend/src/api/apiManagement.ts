import { validFileLimits, type FileLimits } from './chatAttachments'
import { api, type ApiResponse } from './client'

export const apiScopes = [
  { value: 'agents:read', label: '列出授权智能体' },
  { value: 'agents:run', label: '调用智能体' },
  { value: 'runs:read', label: '查询本 Key 的运行记录' },
  { value: 'runs:approve', label: '确认 MCP 调用' },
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

const valueTypes = ['string', 'int', 'float', 'bool', 'array', 'object'] as const
type WorkflowValueType = typeof valueTypes[number]
const fileTypes = ['file', 'array[file]'] as const
type WorkflowFileType = typeof fileTypes[number]
const inputTypes = [...valueTypes, ...fileTypes]

export function isWorkflowFileField(field: WorkflowInputField): field is WorkflowInputField & { type: WorkflowFileType } {
  return field.type === 'file' || field.type === 'array[file]'
}

export function isWorkflowValueField(field: WorkflowInputField): field is WorkflowInputField & { type: WorkflowValueType } {
  return !isWorkflowFileField(field)
}

export interface WorkflowInputField {
  name: string
  type: typeof inputTypes[number]
  required: boolean
  has_default?: boolean
  accepts_images?: boolean
  accepts_files?: boolean
}

export interface ReleasedAgent extends ApiResponseSettings {
  accepts_images?: boolean
  accepts_files?: boolean
  file_limits?: FileLimits
  id: string
  name: string
  mode: 'workflow' | 'harness'
  include_steps?: boolean
  input_fields?: WorkflowInputField[]
}

export interface KeyInput {
  name: string
  scopes: string[]
  all_apps?: boolean
  app_ids: string[]
  app_scopes?: Record<string, string[]>
  enabled: boolean
}

export interface ApiKey extends KeyInput {
  id: string
  masked_key: string
  has_secret?: boolean
  can_reveal?: boolean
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
const isID = (id: unknown) => typeof id === 'string' && /^[1-9]\d{0,18}$/.test(id) &&
  (id.length < 19 || id <= '9223372036854775807')
const mismatch = '未能核对 API Key 信息，请重新加载'

function keyMask(mask: string) {
  if (typeof mask !== 'string') return
  if (/^flq_[\w-]{4}(?:[\w-]{4})?…$/.test(mask)) return { prefix: mask.slice(0, -1), suffix: '' }
  // Older servers included the last four characters. Check them but never display them.
  if (/^flq_[\w-]{4}••••[\w-]{4}$/.test(mask)) return { prefix: mask.slice(0, 8), suffix: mask.slice(-4) }
}

export function displayKey(mask: string): string {
  const parts = keyMask(mask)
  return parts ? parts.prefix + '****' : ''
}

export function matchesKey(secret: string, mask: string): boolean {
  const parts = keyMask(mask)
  return !!parts && typeof secret === 'string' && /^flq_[\w-]{43}$/.test(secret) &&
    secret.startsWith(parts.prefix) && secret.endsWith(parts.suffix)
}

function dataOf<T>(body: ApiResponse<T>) {
  if (body?.status !== 0) throw new Error(mismatch)
  return body.data
}

function checkedAgent(app: ReleasedAgent): ReleasedAgent {
  if (!app || !isID(app.id) || typeof app.name !== 'string' || !['workflow', 'harness'].includes(app.mode)) {
    throw new Error(mismatch)
  }
  const agent: ReleasedAgent = { id: app.id, name: app.name, mode: app.mode }
  for (const flag of ['stream', 'async', 'accepts_images', 'accepts_files'] as const) {
    if (app[flag] === undefined) continue
    if (typeof app[flag] !== 'boolean') throw new Error(mismatch)
    agent[flag] = app[flag]
  }
  if (app.file_limits != null) {
    if (!validFileLimits(app.file_limits)) throw new Error(mismatch)
    agent.file_limits = app.file_limits
  }
  if (agent.stream && agent.async) throw new Error(mismatch)
  if (app.include_steps !== undefined) {
    if (app.mode !== 'harness' || typeof app.include_steps !== 'boolean') throw new Error(mismatch)
    agent.include_steps = app.include_steps
  }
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
    if (isWorkflowFileField(result)) {
      if (result.required || field.has_default || [field.accepts_images, field.accepts_files].some(value =>
        value !== undefined && typeof value !== 'boolean')) throw new Error(mismatch)
      if (field.accepts_images !== undefined) result.accepts_images = field.accepts_images
      if (field.accepts_files !== undefined) result.accepts_files = field.accepts_files
    } else if (field.has_default !== undefined) {
      result.has_default = field.has_default
    }
    return result
  })
  return agent
}

// Empty IDs alone never imply access to every current and future release.
function validSharedTargets(input: KeyInput) {
  const { all_apps, app_ids } = input
  if (!Array.isArray(app_ids)) return false
  if (all_apps === true) return Object.prototype.hasOwnProperty.call(input, 'all_apps') && app_ids.length === 0
  return (all_apps === false || all_apps === undefined) && app_ids.length > 0 &&
    new Set(app_ids).size === app_ids.length && [...app_ids].every(isID)
}

function validScopes(scopes: string[]) {
  return Array.isArray(scopes) && scopes.length > 0 && new Set(scopes).size === scopes.length &&
    [...scopes].every(scope => apiScopes.some(item => item.value === scope))
}

export function keyGrantError(input: KeyInput) {
  const { scopes, app_scopes, app_ids, all_apps } = input
  if (app_scopes !== undefined) {
    if (all_apps !== false || !Array.isArray(scopes) || scopes.length || !Array.isArray(app_ids) || app_ids.length ||
      !app_scopes || typeof app_scopes !== 'object' || Array.isArray(app_scopes) ||
      !Object.prototype.hasOwnProperty.call(input, 'app_scopes')) return '请检查智能体的授权方式。'
    const rows = Object.entries(app_scopes)
    if (!rows.length) return '请至少为一个智能体选择接口权限。'
    if (rows.some(([id, grants]) => !isID(id) || !validScopes(grants))) return '请检查各智能体的接口权限。'
    return ''
  }
  if (!validScopes(scopes)) return '请至少选择一项有效的接口权限。'
  if (!validSharedTargets(input)) return '请选择全部智能体或至少一个已发布的智能体。'
  return ''
}

export function keyAppIDs(key: KeyInput): string[] {
  if (key.all_apps) return []
  return key.app_scopes === undefined ? key.app_ids : Object.keys(key.app_scopes)
}

export function scopesForApp(key: KeyInput, id: string): string[] {
  if (!isID(id)) return []
  if (key.app_scopes !== undefined) {
    return Object.prototype.hasOwnProperty.call(key.app_scopes, id) ? key.app_scopes[id] : []
  }
  return key.all_apps === true || key.app_ids.includes(id) ? key.scopes : []
}

// The catalog must never retain a secret, ciphertext or other private server fields.
const publicKeyFields = new Set<string>([
  'id', 'name', 'masked_key', 'has_secret', 'can_reveal', 'enabled', 'issuer_valid', 'revision',
  'scopes', 'app_ids', 'all_apps', 'app_scopes', 'created_at', 'last_used_at',
] satisfies (keyof ApiKey)[])

function checkedKey(input: ApiKey) {
  const row = { ...input }
  if (!isID(row.id) || Object.keys(row).some(field => !publicKeyFields.has(field)) || !displayKey(row.masked_key) ||
    (row.has_secret !== undefined && typeof row.has_secret !== 'boolean') ||
    (row.can_reveal !== undefined && typeof row.can_reveal !== 'boolean') ||
    typeof row.created_at !== 'string' || (row.last_used_at != null && typeof row.last_used_at !== 'string') ||
    typeof row.name !== 'string' || typeof row.enabled !== 'boolean' || typeof row.issuer_valid !== 'boolean' ||
    !Number.isSafeInteger(row.revision) || row.revision < 1 || keyGrantError(row)) {
    throw new Error(mismatch)
  }
  return row
}

export function sameGrants(a: string[], b: string[]) {
  const selected = new Set(a)
  return a.length === b.length && selected.size === b.length && new Set(b).size === b.length && b.every(id => selected.has(id))
}

export function sameAppScopes(a: KeyInput['app_scopes'], b: KeyInput['app_scopes']) {
  if (a === undefined || b === undefined) return a === b
  return Object.keys(a).length === Object.keys(b).length && Object.entries(a).every(([id, scopes]) =>
    Object.prototype.hasOwnProperty.call(b, id) && sameGrants(scopes, b[id]))
}

export function keyInputError(input: KeyInput) {
  const title = input.name.trim()
  if (!title || Array.from(title).length > 64 || /\p{Cc}/u.test(title)) return '请输入 1 到 64 个字符的名称，不含控制字符。'
  return keyGrantError(input)
}

function fields(input: KeyInput): KeyInput {
  const error = keyInputError(input)
  if (error) throw new Error(error)
  const { name, enabled, scopes, app_ids, all_apps, app_scopes } = input
  if (typeof enabled !== 'boolean') throw new Error(mismatch)
  return {
    name: name.trim(), enabled, scopes: [...scopes], app_ids: [...app_ids],
    ...(all_apps === undefined ? {} : { all_apps }),
    ...(app_scopes === undefined ? {} : {
      app_scopes: Object.fromEntries(Object.entries(app_scopes).map(([id, grants]) => [id, [...grants]])),
    }),
  }
}

function checkedSave(saved: ApiKey, input: KeyInput, previous?: ApiKey) {
  const row = checkedKey(saved)
  if ((previous && (row.id !== previous.id || row.revision !== previous.revision + 1 ||
    displayKey(row.masked_key) !== displayKey(previous.masked_key))) ||
    row.enabled !== input.enabled || row.name !== input.name || (row.all_apps ?? false) !== (input.all_apps ?? false) ||
    !sameGrants(input.scopes, row.scopes) || !sameGrants(input.app_ids, row.app_ids) ||
    !sameAppScopes(input.app_scopes, row.app_scopes)) throw new Error(mismatch)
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
      const body = fields(input)
      const result = await api.post<ApiResponse<{ key: ApiKey; secret: string }>>(base, body, options)
      const data = dataOf(result.data)
      if (!data || !matchesKey(data.secret, data.key?.masked_key)) throw new Error(mismatch)
      return { key: checkedSave(data.key, body), secret: data.secret }
    },
    async reveal(row: ApiKey, signal: AbortSignal): Promise<string> {
      signal.throwIfAborted()
      const { id, revision, masked_key, has_secret, can_reveal, issuer_valid } = checkedKey(row)
      if (has_secret !== true || can_reveal !== true || !issuer_valid) throw new Error('当前 API Key 不支持查看。')
      const result = await api.post<ApiResponse<{ id: string; revision: number; secret: string }>>(
        path(row) + '/reveal', { revision }, { ...options, signal },
      )
      signal.throwIfAborted()
      const data = dataOf(result.data)
      if (data?.id !== id || data.revision !== revision || !matchesKey(data.secret, masked_key)) throw new Error(mismatch)
      return data.secret
    },
    async update(row: ApiKey, input: KeyInput) {
      const body = fields(input)
      const result = await api.put<ApiResponse<ApiKey>>(path(row), { ...body, revision: row.revision }, options)
      return checkedSave(dataOf(result.data), body, row)
    },
    async revoke(row: ApiKey) {
      const result = await api.delete<ApiResponse>(path(row), { ...options, params: { revision: row.revision } })
      dataOf(result.data)
    },
  }
}
