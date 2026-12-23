import { api, type ApiResponse } from './client'

export type Policy = 'auto' | 'confirm' | 'admin' | 'deny'
export type Effect = 'read' | 'write'
export const policyLabels: Record<Policy, string> = {
  deny: '禁止调用', confirm: '发起人确认', admin: '管理员审批', auto: '自动执行',
}
export const authLabels = { none: '无需认证', bearer: 'Bearer Token', api_key: '自定义请求头' }
export type AuthType = keyof typeof authLabels

const reservedHeaders = new Set([
  'accept', 'authorization', 'cache-control', 'connection', 'cookie', 'cookie2', 'date', 'expect', 'forwarded',
  'from', 'host', 'http2-settings', 'keep-alive', 'max-forwards', 'origin', 'pragma', 'range', 'referer',
  'te', 'trailer', 'transfer-encoding', 'upgrade', 'user-agent', 'via', 'warning', 'www-authenticate',
  'allow', 'location', 'retry-after', 'server', 'set-cookie', 'vary', 'traceparent', 'tracestate', 'baggage',
  'idempotency-key', 'x-idempotency-key', 'cache-key', 'x-cache-key', 'surrogate-key', 'lock-token',
  'x-rewrite-url', 'x-method-override', 'x-host', 'x-url-scheme', 'x-request-id', 'x-correlation-id',
])

export function validApiKeyHeader(name: string) {
  return name.length <= 64 && /^[a-z][a-z0-9]*(-[a-z0-9]+)*$/i.test(name) &&
    !/^(accept|access-control|content|if|mcp|proxy|sec|websocket|x-forwarded|x-original|x-http|x-proxy|x-real)-/i.test(name) &&
    !reservedHeaders.has(name.toLowerCase())
}

export interface ToolPolicy {
  enabled: boolean
  policy: Policy
  effect: Effect
}

type ToolUpdate =
  | { enabled: boolean; policy?: never; effect?: never }
  | { enabled?: never; policy: Policy; effect: Effect }

export interface McpTool extends ToolPolicy {
  id: string
  name: string
  description: string
  version_id?: string
  input_schema: Record<string, unknown>
}

export interface ConnectionFields {
  name: string
  endpoint: string
  auth_mode: 'service' | 'personal'
  auth_type: AuthType
  api_key_header?: string
  enabled: boolean
}
export interface Connection extends ConnectionFields {
  id: string
  scope: 'workspace' | 'builtin'
  revision: number
  credential_configured: boolean
  tools: McpTool[]
}
export interface Catalog {
  can_manage: boolean
  connections: Connection[]
}

export interface SyncPreview {
  preview_id: string
  added: string[]
  changed: string[]
  removed: string[]
  unchanged: number
}

export interface ToolBinding {
  connection_id: string
  tool_id: string
  // Legacy wire fields. Neither field participates in a tool's identity.
  tool_version_id?: string
  follow_latest?: boolean
}

export function toolBindingKey({ connection_id, tool_id }: ToolBinding) {
  return JSON.stringify([connection_id, tool_id])
}

export interface Approval {
  origin?: 'api'
  skill_path?: string
  skill_scope?: string
  skill_version_id?: string
  id: string
  revision: number
  run_id: string
  app_id: string
  role_name: string
  connection_name?: string
  auth_mode?: 'service' | 'personal'
  tool_name: string
  policy: 'confirm' | 'admin'
  effect: Effect
  status: 'pending'
  expires_at: number
  argument_keys: string[]
  argument_digest: string
  can_approve: boolean
}
export type Decision = 'approve' | 'reject'

const options = { skipSuccessToast: true, skipErrorToast: true, timeout: 30000 }

export function connectionLabel(row: Connection) {
  return (row.scope === 'builtin' ? '内置' : '工作空间') + ' · ' + row.name
}

export function toolAvailable(row: Connection, tool: McpTool) {
  return row.enabled && tool.enabled && tool.policy !== 'deny'
}

export function canEnableAdded(row: Connection, preview: SyncPreview) {
  return row.scope === 'workspace' && row.enabled && (row.auth_mode === 'service' || row.credential_configured) &&
    preview.added.length > 0
}

function checkEnabled(row: Connection, preview: SyncPreview, saved: Connection) {
  if (saved.id !== row.id || saved.scope !== row.scope || !saved.enabled || saved.revision !== row.revision + 1) {
    throw new Error('服务信息已变化，请刷新后重试')
  }
  const previous = new Map(row.tools.map(tool => [tool.name, tool]))
  const expected = new Set([...previous.keys(), ...preview.added])
  for (const name of preview.removed) expected.delete(name)
  const invalid = saved.tools.length !== preview.added.length + preview.changed.length + preview.unchanged ||
    saved.tools.some(tool => {
      if (!expected.delete(tool.name)) return true
      const old = previous.get(tool.name)
      if (preview.added.includes(tool.name)) {
        return !!old || !tool.enabled || tool.effect !== 'write' || (tool.policy !== 'confirm' && tool.policy !== 'admin')
      }
      if (!old || old.id !== tool.id) return true
      if (preview.changed.includes(tool.name)) return tool.enabled || tool.policy !== 'deny' || tool.effect !== 'write'
      return tool.enabled !== old.enabled || tool.policy !== old.policy || tool.effect !== old.effect || tool.version_id !== old.version_id
    })
  if (invalid || expected.size) throw new Error('未能核对新增工具的启用状态，请刷新后重试')
}

function connection(row: Connection) {
  if (!row?.id || typeof row.id !== 'string' || !Number.isSafeInteger(row.revision) ||
    (row.scope !== undefined && row.scope !== 'workspace' && row.scope !== 'builtin') ||
    !['service', 'personal'].includes(row.auth_mode) || typeof row.name !== 'string' ||
    typeof row.endpoint !== 'string' || typeof row.enabled !== 'boolean' || typeof row.credential_configured !== 'boolean' ||
    (row.tools != null && (!Array.isArray(row.tools) || row.tools.some(tool => !tool ||
      ![tool.id, tool.name].every(v => typeof v === 'string' && v) ||
      (tool.version_id !== undefined && typeof tool.version_id !== 'string') ||
      (tool.description != null && typeof tool.description !== 'string') || typeof tool.enabled !== 'boolean' ||
      !['auto', 'confirm', 'admin', 'deny'].includes(tool.policy) || !['write', 'read'].includes(tool.effect))))) {
    throw new Error('无法读取 MCP 服务信息，请刷新后重试')
  }
  // Earlier responses represented service connections without a token as keyless.
  const auth = row.auth_type === undefined
    ? row.auth_mode === 'personal' || row.credential_configured ? 'bearer' : 'none'
    : row.auth_type
  if (!['none', 'bearer', 'api_key'].includes(auth) || 'token' in row ||
    (auth === 'none' && (row.auth_mode === 'personal' || row.credential_configured)) ||
    (auth === 'api_key' ? typeof row.api_key_header !== 'string' || !validApiKeyHeader(row.api_key_header)
      : row.api_key_header !== undefined && row.api_key_header !== '')) {
    throw new Error('无法核对 MCP 认证方式，请刷新后重试')
  }
  const tools = row.tools ?? []
  const normalized = { ...row, auth_type: auth, api_key_header: row.api_key_header?.toLowerCase() || undefined }
  if (row.scope === 'builtin') {
    return { ...normalized, endpoint: '', tools: tools.filter(tool => toolAvailable(row, tool)) }
  }
  // Servers predating system connections returned workspace connections without a scope.
  return { ...normalized, scope: row.scope ?? 'workspace', tools }
}

export function mcpApi(workspace: string) {
  const base = '/v1/workspace/' + encodeURIComponent(workspace)
  const list = base + '/mcp/connections'
  const path = (id: string) => list + '/' + encodeURIComponent(id)
  const approvals = base + '/approvals'
  return {
    async catalog(signal: AbortSignal): Promise<Catalog> {
      const { data: { data } } = await api.get<ApiResponse<Catalog>>(list, { ...options, signal })
      const connections = (data.connections ?? []).map(connection)
        .filter(row => row.scope !== 'builtin' || row.tools.length > 0)
      return { can_manage: data.can_manage === true, connections }
    },
    async save(body: ConnectionFields & { token?: string }, existing?: Connection) {
      const { data } = existing
        ? await api.put<ApiResponse<Connection>>(path(existing.id), { ...body, revision: existing.revision }, options)
        : await api.post<ApiResponse<Connection>>(list, body, options)
      const saved = connection(data.data)
      if (saved.auth_mode !== body.auth_mode || saved.auth_type !== body.auth_type ||
        saved.api_key_header !== body.api_key_header?.toLowerCase() ||
        (saved.auth_mode === 'service' && saved.credential_configured !== (body.auth_type !== 'none'))) {
        throw new Error('未能核对 MCP 认证设置，请刷新后重试')
      }
      return saved
    },
    async credential(row: Connection, token: string) {
      const { data } = await api.put<ApiResponse<Connection>>(path(row.id) + '/credential', { token, revision: row.revision }, options)
      const saved = connection(data.data)
      if (saved.scope !== row.scope || saved.auth_mode !== 'personal' || saved.auth_type !== row.auth_type ||
        saved.api_key_header !== row.api_key_header || saved.credential_configured !== !!token) {
        throw new Error('未能核对个人凭据状态，请刷新后重试')
      }
      return saved
    },
    async test({ id, revision }: Connection) {
      const { data } = await api.post<ApiResponse<{ tool_count: number }>>(path(id) + '/test', { revision }, options)
      return data.data.tool_count
    },
    async preview(row: Connection) {
      const { id, revision } = row
      const { data: { data } } = await api.post<ApiResponse<SyncPreview>>(path(id) + '/preview', { revision }, options)
      if (!data || !/^[a-f0-9]{64}$/i.test(data.preview_id) || !Number.isSafeInteger(data.unchanged) || data.unchanged < 0 ||
        [data.added, data.changed, data.removed].some(rows => rows != null &&
          (!Array.isArray(rows) || rows.some(name => typeof name !== 'string' || !name) || new Set(rows).size !== rows.length))) {
        throw new Error('无法核对工具变化，请刷新后重试')
      }
      return { ...data, added: data.added ?? [], changed: data.changed ?? [], removed: data.removed ?? [] }
    },
    async sync(row: Connection, preview: SyncPreview, enableAdded = false) {
      if (enableAdded && !canEnableAdded(row, preview)) throw new Error('当前预览不支持批量启用工具')
      const body = { revision: row.revision, preview_id: preview.preview_id, ...(enableAdded ? { enable_added: true } : {}) }
      const { data } = await api.post<ApiResponse<Connection>>(path(row.id) + '/sync', body, options)
      const saved = connection(data.data)
      if (enableAdded) checkEnabled(row, preview, saved)
      return saved
    },
    async configure(row: Connection, toolId: string, update: ToolUpdate) {
      const current = row.tools.find(tool => tool.id === toolId)
      if (row.scope !== 'workspace' || !current) throw new Error('工具不属于当前工作空间服务，请刷新后重试')
      // Both controls use the same versioned review endpoint.
      const body = {
        revision: row.revision,
        enabled: update.enabled ?? current.enabled,
        policy: update.policy ?? current.policy,
        effect: update.effect ?? current.effect,
      }
      const url = path(row.id) + '/tools/' + encodeURIComponent(toolId)
      const { data } = await api.put<ApiResponse<Connection>>(url, body, options)
      const saved = connection(data.data)
      const tool = saved.tools.find(item => item.id === toolId)
      if (saved.id !== row.id || saved.scope !== row.scope || saved.revision !== row.revision + 1 ||
        !tool || tool.name !== current.name || tool.enabled !== body.enabled || tool.policy !== body.policy || tool.effect !== body.effect) {
        throw new Error('未能核对工具状态，请刷新后重试')
      }
      return saved
    },
    async pending(signal: AbortSignal) {
      const { data } = await api.get<ApiResponse<{ items: Approval[] }>>(approvals, { ...options, signal })
      return data.data.items ?? []
    },
    async decide(id: string, revision: number, decision: Decision, command: string, remember?: boolean) {
      const { data } = await api.post<ApiResponse<{ id: string; status: string }>>(
        approvals + '/' + encodeURIComponent(id) + '/decisions',
        { expected_revision: revision, decision, command_id: command, remember }, options,
      )
      if (data.data?.id !== id || data.data.status !== (decision === 'approve' ? 'approved' : 'rejected')) {
        throw new Error('未能核对审批结果，请刷新确认')
      }
    },
  }
}
