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
  description: string
  input_schema: Record<string, unknown>
}

export interface Connection extends Resource {
  endpoint: string
  auth_mode: 'service' | 'personal'
  credential_configured: boolean
  tools: Tool[]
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

type ConnectionInput = Pick<Connection, 'name' | 'endpoint' | 'auth_mode' | 'enabled'> & { token?: string }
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
  if (!['service', 'personal'].includes(row.auth_mode) || typeof row.endpoint !== 'string' ||
    typeof row.credential_configured !== 'boolean' || (row.tools ?? []).some(tool =>
      !validID(tool?.id) || typeof tool.name !== 'string' ||
      !Object.keys(policies).includes(tool.policy) || !Object.keys(effects).includes(tool.effect) ||
      typeof tool.enabled !== 'boolean')) throw new ApiError('无法核对 MCP 服务信息，请重新加载。')
  return { ...row, tools: row.tools ?? [] }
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
    save: (input: ConnectionInput, row?: Connection) => row
      ? writeConnection(connectionURL(row), 'PUT', { ...input, revision: row.revision }, row)
      : writeConnection(connections, 'POST', input),
    credential: (row: Connection, token: string) =>
      writeConnection(connectionURL(row) + '/credential', 'PUT', { token, revision: row.revision }, row),
    async test(row: Connection, signal: AbortSignal) {
      const data = await request<{ tool_count: number }>(connectionURL(row) + '/test', 'POST', { revision: row.revision }, signal)
      if (!count(data?.tool_count)) throw new ApiError('无法核对测试结果，请重新加载。')
      return data
    },
    async preview(row: Connection, signal: AbortSignal) {
      const data = await request<Preview>(connectionURL(row) + '/preview', 'POST', { revision: row.revision }, signal)
      if (!data || !/^[a-f0-9]{64}$/i.test(data.preview_id) || !count(data.unchanged) ||
        [data.added, data.changed, data.removed].some(names => names != null &&
          (!Array.isArray(names) || names.some(name => typeof name !== 'string')))) {
        throw new ApiError('无法核对工具变化，请重新加载。')
      }
      return { ...data, added: data.added ?? [], changed: data.changed ?? [], removed: data.removed ?? [] }
    },
    sync: (row: Connection, preview: Preview) =>
      writeConnection(connectionURL(row) + '/sync', 'POST', { revision: row.revision, preview_id: preview.preview_id }, row),
    configure: (row: Connection, tool: Tool, policy: ToolPolicy) =>
      writeConnection(connectionURL(row) + '/tools/' + encodeURIComponent(tool.id), 'PUT', { ...policy, revision: row.revision }, row),
  }
  return { workspace, skills, mcp }
}

export const systemCatalog = catalogApi()
