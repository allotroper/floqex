import { ApiError, request } from './api'

interface Resource {
  id: string
  name: string
  enabled: boolean
  revision: number
  scope: 'builtin' | 'workspace'
  workspace_id?: string
}

export interface Skill extends Resource {
  description: string
  has_draft: boolean
  version_id: string
}

export interface SkillContent {
  name: string
  description: string
  body: string
  files: Record<string, string>
  required_tool_ids?: string[]
}

export interface SkillDetail {
  skill: Skill
  draft?: SkillContent
  published?: SkillContent
}

export const policies = { deny: '禁止调用', confirm: '发起人确认', admin: '工作空间管理员审批', auto: '自动执行' }
export const effects = { read: '只读', write: '可写入' }

export interface ToolPolicy {
  enabled: boolean
  policy: keyof typeof policies
  effect: keyof typeof effects
}

export interface Tool extends ToolPolicy {
  id: string
  name: string
  version_id?: string
  description: string
  input_schema: Record<string, unknown>
}

export interface Connection extends Resource {
  endpoint: string
  auth_mode: 'service' | 'personal'
  auth_type: 'none' | 'bearer' | 'api_key'
  api_key_header?: string
  credential_configured: boolean
  tools: Tool[]
}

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

export interface DomainPolicy {
  mode: 'disabled' | 'allowlist' | 'unrestricted'
  hosts: string[]
  revision: number
  source: 'environment' | 'database'
}

function checkDomainPolicy(data: DomainPolicy) {
  if (!['disabled', 'allowlist', 'unrestricted'].includes(data?.mode) ||
    !Number.isSafeInteger(data.revision) || data.revision < 0 ||
    data.source !== (data.revision === 0 ? 'environment' : 'database') ||
    !Array.isArray(data.hosts) || data.hosts.some(host => typeof host !== 'string') ||
    (data.mode === 'allowlist' && !data.hosts.length)) {
    throw new ApiError('无法核对 MCP 域名访问设置，请重新加载。')
  }
  return data
}

// This policy covers both catalogs, regardless of the selected workspace.
const domainPolicyPath = '/mcp/domain-policy'
export const domainPolicyApi = {
  async load(signal: AbortSignal) {
    return checkDomainPolicy(await request<DomainPolicy>(domainPolicyPath, 'GET', undefined, signal))
  },
  async save({ mode, hosts, revision }: Omit<DomainPolicy, 'source'>) {
    const saved = checkDomainPolicy(await request<DomainPolicy>(domainPolicyPath, 'PUT', { mode, hosts, revision }))
    if (saved.revision <= revision || saved.mode !== mode) throw new ApiError('无法确认保存结果，请重新加载域名访问设置。')
    return saved
  },
}

type ConnectionInput = Pick<Connection, 'name' | 'endpoint' | 'auth_mode' | 'auth_type' | 'api_key_header' | 'enabled'> & { token?: string }
export interface Preview {
  preview_id: string
  added: string[]
  changed: string[]
  removed: string[]
  unchanged: number
}

export interface CatalogWorkspace {
  id: string
  name: string
  skill_count: number
  mcp_count: number
  tool_count: number
}

const validID = (id: unknown) => typeof id === 'string' && /^[1-9]\d{0,18}$/.test(id)
const count = (n: number) => Number.isSafeInteger(n) && n >= 0
export const pageSize = 20

export async function workspaces(signal: AbortSignal, filter: { keyword: string; page: number } | { id: string }) {
  if ('id' in filter && !validID(filter.id)) throw new ApiError('工作空间 ID 无效，请返回列表。')
  const query = 'id' in filter ? new URLSearchParams({ workspace_id: filter.id })
    : new URLSearchParams({ keyword: filter.keyword.trim(), page: String(filter.page), per_page: String(pageSize) })
  const data = await request<{ items: CatalogWorkspace[]; total: number }>('/catalog/workspaces?' + query, 'GET', undefined, signal)
  if (!count(data?.total) || !Array.isArray(data.items) || data.items.length > data.total ||
    data.items.some(item => !validID(item?.id) || typeof item.name !== 'string' ||
      ![item.skill_count, item.mcp_count, item.tool_count].every(count))) {
    throw new ApiError('无法核对工作空间列表，请重新加载。')
  }
  if ('id' in filter && (data.total !== 1 || data.items[0]?.id !== filter.id)) {
    throw new ApiError('找不到该工作空间，请返回列表重新选择。')
  }
  return data
}

function check(row: Resource, workspaceId?: string, expectedId?: string) {
  const inScope = workspaceId
    ? row?.scope === 'workspace' && row.workspace_id === workspaceId
    : row?.scope === 'builtin' && (!row.workspace_id || row.workspace_id === '0')
  if (!inScope || !validID(row.id) || (expectedId && row.id !== expectedId) ||
    !Number.isSafeInteger(row.revision) || row.revision < 1 || typeof row.enabled !== 'boolean' ||
    typeof row.name !== 'string') throw new ApiError('无法核对资源信息或所属范围，请重新加载。')
}

function checkSkill(row: Skill, workspaceId?: string, expectedId?: string) {
  check(row, workspaceId, expectedId)
  if (typeof row.version_id !== 'string' || typeof row.description !== 'string' || typeof row.has_draft !== 'boolean' ||
    (row.enabled && !row.version_id)) throw new ApiError('无法核对技能状态，请重新加载。')
  return row
}

function checkConnection(row: Connection, workspaceId?: string, expectedId?: string) {
  check(row, workspaceId, expectedId)
  // Older servers only supported Bearer and keyless service accounts.
  const authType = row.auth_type === undefined
    ? row.auth_mode === 'personal' || row.credential_configured ? 'bearer' : 'none'
    : row.auth_type
  if (!['service', 'personal'].includes(row.auth_mode) || typeof row.endpoint !== 'string' || 'token' in row ||
    !['none', 'bearer', 'api_key'].includes(authType) ||
    (authType === 'none' && (row.auth_mode === 'personal' || row.credential_configured)) ||
    (authType === 'api_key' ? typeof row.api_key_header !== 'string' || !validApiKeyHeader(row.api_key_header)
      : row.api_key_header !== undefined && row.api_key_header !== '') ||
    typeof row.credential_configured !== 'boolean' || !Array.isArray(row.tools ?? []) || (row.tools ?? []).some(tool =>
      !validID(tool?.id) || typeof tool.name !== 'string' || !tool.name ||
      (tool.version_id !== undefined && typeof tool.version_id !== 'string') ||
      !Object.keys(policies).includes(tool.policy) || !Object.keys(effects).includes(tool.effect) ||
      typeof tool.enabled !== 'boolean')) throw new ApiError('无法核对 MCP 服务信息，请重新加载。')
  return { ...row, auth_type: authType, api_key_header: row.api_key_header?.toLowerCase() || undefined, tools: row.tools ?? [] }
}

function verifySync(row: Connection, preview: Preview, saved: Connection, enableAdded: boolean) {
  const previous = new Map(row.tools.map(tool => [tool.name, tool]))
  const expected = new Set([...previous.keys(), ...preview.added])
  for (const name of preview.removed) expected.delete(name)
  const invalid = !saved.enabled || saved.revision !== row.revision + 1 ||
    saved.tools.length !== preview.added.length + preview.changed.length + preview.unchanged ||
    saved.tools.some(tool => {
      if (!expected.delete(tool.name)) return true
      if (!enableAdded) return false
      const old = previous.get(tool.name)
      if (preview.added.includes(tool.name)) {
        return !!old || !tool.enabled || tool.effect !== 'write' || (tool.policy !== 'confirm' && tool.policy !== 'admin')
      }
      if (!old || old.id !== tool.id) return true
      if (preview.changed.includes(tool.name)) return tool.enabled || tool.policy !== 'deny' || tool.effect !== 'write'
      return tool.enabled !== old.enabled || tool.policy !== old.policy || tool.effect !== old.effect || tool.version_id !== old.version_id
    })
  if (invalid || expected.size) throw new ApiError('无法核对同步结果，请刷新服务列表后检查工具状态。', 'sync_unverified')
  return saved
}

// A dialog keeps the catalog it opened with. Never derive a write target from a response or from a later URL.
export function catalogApi(workspace?: CatalogWorkspace) {
  const id = workspace?.id
  if (workspace && !validID(id)) throw new ApiError('无效的工作空间')
  const prefix = id ? '/workspaces/' + id : ''
  const skillBase = prefix + '/skills'
  const connections = prefix + '/mcp/connections'
  function item(base: string, row: Resource) {
    check(row, id)
    return base + '/' + row.id
  }
  const skillURL = (row: Skill) => item(skillBase, row)
  const connectionURL = (row: Connection) => item(connections, row)
  const writeSkill = async (path: string, method: string, body: unknown, row?: Skill) =>
    checkSkill(await request<Skill>(path, method, body), id, row?.id)
  const writeConnection = async (path: string, method: string, body: unknown, row?: Connection) =>
    checkConnection(await request<Connection>(path, method, body), id, row?.id)

  const skills = {
    async list(signal: AbortSignal) {
      const data = await request<{ skills: Skill[] }>(skillBase, 'GET', undefined, signal)
      return (data.skills ?? []).map(row => checkSkill(row, id))
    },
    async detail(row: Skill, signal: AbortSignal) {
      const data = await request<SkillDetail>(skillURL(row), 'GET', undefined, signal)
      const current = checkSkill(data.skill, id, row.id)
      if ((!data.draft && !data.published) || current.has_draft !== !!data.draft || !!current.version_id !== !!data.published) {
        throw new ApiError('技能版本不完整，请重新加载。')
      }
      for (const content of [data.draft, data.published]) {
        if (!content) continue
        if (![content.name, content.description, content.body].every(v => typeof v === 'string') ||
          (content.files != null && (typeof content.files !== 'object' || Array.isArray(content.files) ||
            Object.values(content.files).some(v => typeof v !== 'string'))) ||
          (content.required_tool_ids != null && (!Array.isArray(content.required_tool_ids) ||
            !content.required_tool_ids.every(validID)))) {
          throw new ApiError('无法读取技能内容，请重新加载。')
        }
        content.files ??= {}
      }
      return data
    },
    save: (content: SkillContent, row?: Skill) => row
      ? writeSkill(skillURL(row), 'PUT', { ...content, revision: row.revision }, row)
      : writeSkill(skillBase, 'POST', content),
    upload(file: File) {
      const body = new FormData()
      body.append('file', file)
      return writeSkill(skillBase + '/import', 'POST', body)
    },
    publish: (row: Skill) => writeSkill(skillURL(row) + '/publish', 'POST', { revision: row.revision }, row),
    toggle: (row: Skill) => writeSkill(skillURL(row) + '/enabled', 'PUT', { revision: row.revision, enabled: !row.enabled }, row),
    archive: (row: Skill) => writeSkill(skillURL(row) + '?revision=' + row.revision, 'DELETE', undefined, row),
  }

  const mcp = {
    async list(signal: AbortSignal) {
      const data = await request<{ connections: Connection[] }>(connections, 'GET', undefined, signal)
      return (data.connections ?? []).map(row => checkConnection(row, id))
    },
    async save(input: ConnectionInput, row?: Connection) {
      const saved = row
        ? await writeConnection(connectionURL(row), 'PUT', { ...input, revision: row.revision }, row)
        : await writeConnection(connections, 'POST', input)
      if (saved.auth_mode !== input.auth_mode || saved.auth_type !== input.auth_type ||
        saved.api_key_header !== input.api_key_header?.toLowerCase() ||
        (saved.auth_mode === 'service' && saved.credential_configured !== (input.auth_type !== 'none'))) {
        throw new ApiError('无法确认 MCP 认证方式，请刷新后核对。')
      }
      return saved
    },
    async credential(row: Connection, token: string) {
      const saved = await writeConnection(connectionURL(row) + '/credential', 'PUT', { token, revision: row.revision }, row)
      if (saved.auth_mode !== 'personal' || saved.auth_type !== row.auth_type ||
        saved.api_key_header !== row.api_key_header || saved.credential_configured !== !!token) {
        throw new ApiError('无法确认发现凭据状态，请刷新后核对。')
      }
      return saved
    },
    async test(row: Connection, signal: AbortSignal) {
      const data = await request<{ tool_count: number }>(connectionURL(row) + '/test', 'POST', { revision: row.revision }, signal)
      if (!count(data?.tool_count)) throw new ApiError('无法核对测试结果，请重新加载。')
      return data
    },
    async preview(row: Connection, signal: AbortSignal) {
      const data = await request<Preview>(connectionURL(row) + '/preview', 'POST', { revision: row.revision }, signal)
      if (!data || !/^[a-f0-9]{64}$/i.test(data.preview_id) || !count(data.unchanged) ||
        [data.added, data.changed, data.removed].some(names => names != null &&
          (!Array.isArray(names) || names.some(name => typeof name !== 'string' || !name) || new Set(names).size !== names.length))) {
        throw new ApiError('无法核对工具变化，请重新加载。')
      }
      return { ...data, added: data.added ?? [], changed: data.changed ?? [], removed: data.removed ?? [] }
    },
    async sync(row: Connection, preview: Preview, enableAdded = false) {
      if (enableAdded && !preview.added.length) throw new ApiError('本次没有新增工具。')
      const saved = await writeConnection(connectionURL(row) + '/sync', 'POST', {
        revision: row.revision, preview_id: preview.preview_id, ...(enableAdded ? { enable_added: true } : {}),
      }, row)
      return verifySync(row, preview, saved, enableAdded)
    },
    async configure(row: Connection, tool: Tool, policy: ToolPolicy) {
      const saved = await writeConnection(connectionURL(row) + '/tools/' + encodeURIComponent(tool.id), 'PUT',
        { ...policy, revision: row.revision }, row)
      const tools = new Map(saved.tools.map(item => [item.id, item]))
      if (saved.revision !== row.revision + 1 || saved.enabled !== row.enabled || saved.endpoint !== row.endpoint ||
        saved.name !== row.name || saved.auth_mode !== row.auth_mode || saved.auth_type !== row.auth_type ||
        saved.api_key_header !== row.api_key_header || saved.tools.length !== row.tools.length ||
        tools.size !== row.tools.length || !tools.has(tool.id) || row.tools.some(previous => {
          const current = tools.get(previous.id)
          const expected = previous.id === tool.id ? policy : previous
          return current?.name !== previous.name || current.enabled !== expected.enabled ||
            current.effect !== expected.effect || current.policy !== expected.policy ||
            (previous.id !== tool.id && current.version_id !== previous.version_id)
        })) throw new ApiError('无法核对工具状态，请刷新服务列表后检查。')
      return saved
    },
  }
  return { workspace, skills, mcp }
}

export const systemCatalog = catalogApi()
