import { api, type ApiResponse } from './client'

export type Policy = 'auto' | 'confirm' | 'admin' | 'deny'
export type Effect = 'read' | 'write'
export const policyLabels: Record<Policy, string> = {
  deny: '禁止调用', confirm: '发起人确认', admin: '管理员审批', auto: '自动执行',
}

export interface ToolPolicy {
  enabled: boolean
  policy: Policy
  effect: Effect
}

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
  const tools = row.tools ?? []
  if (row.scope === 'builtin') {
    return { ...row, endpoint: '', tools: tools.filter(tool => toolAvailable(row, tool)) }
  }
  // Servers predating system connections returned workspace connections without a scope.
  return { ...row, scope: row.scope ?? 'workspace', tools }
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
      return connection(data.data)
    },
    async credential(row: Connection, token: string) {
      const { data } = await api.put<ApiResponse<Connection>>(path(row.id) + '/credential', { token, revision: row.revision }, options)
      const saved = connection(data.data)
      if (saved.scope !== row.scope || saved.auth_mode !== 'personal' || saved.credential_configured !== !!token) {
        throw new Error('未能核对个人凭据状态，请刷新后重试')
      }
      return saved
    },
    async test({ id, revision }: Connection) {
      const { data } = await api.post<ApiResponse<{ tool_count: number }>>(path(id) + '/test', { revision }, options)
      return data.data.tool_count
    },
    async preview({ id, revision }: Connection) {
      const { data: { data } } = await api.post<ApiResponse<SyncPreview>>(path(id) + '/preview', { revision }, options)
      if (!data || !/^[a-f0-9]{64}$/i.test(data.preview_id) || !Number.isSafeInteger(data.unchanged) ||
        [data.added, data.changed, data.removed].some(rows => rows != null &&
          (!Array.isArray(rows) || rows.some(name => typeof name !== 'string')))) {
        throw new Error('无法核对工具变化，请刷新后重试')
      }
      return { ...data, added: data.added ?? [], changed: data.changed ?? [], removed: data.removed ?? [] }
    },
    async sync({ id, revision }: Connection, preview_id: string) {
      const { data } = await api.post<ApiResponse<Connection>>(path(id) + '/sync', { revision, preview_id }, options)
      return connection(data.data)
    },
    async configure({ id, revision }: Connection, tool: string, policy: ToolPolicy) {
      const url = path(id) + '/tools/' + encodeURIComponent(tool)
      const { data } = await api.put<ApiResponse<Connection>>(url, { ...policy, revision }, options)
      return connection(data.data)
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
