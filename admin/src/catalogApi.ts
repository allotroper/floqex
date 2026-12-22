import { ApiError, request } from './api'

interface Resource {
  id: string
  name: string
  enabled: boolean
  revision: number
  scope: 'builtin'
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

function check(row: Resource) {
  if (row?.scope !== 'builtin' || typeof row.id !== 'string' || !/^[1-9]\d*$/.test(row.id) ||
    !Number.isSafeInteger(row.revision) || row.revision < 1 || typeof row.enabled !== 'boolean' ||
    typeof row.name !== 'string') throw new ApiError('无法核对系统资源信息，请重新加载。')
}

function checkSkill(row: Skill) {
  check(row)
  if (typeof row.version_id !== 'string' || typeof row.description !== 'string' || typeof row.has_draft !== 'boolean' ||
    (row.enabled && !row.version_id)) throw new ApiError('无法核对系统技能状态，请重新加载。')
  return row
}

const skillURL = (row: Skill) => '/skills/' + encodeURIComponent(row.id)
export const skills = {
  async list(signal: AbortSignal) {
    const data = await request<{ skills: Skill[] }>('/skills', 'GET', undefined, signal)
    return (data.skills ?? []).map(checkSkill)
  },
  async detail(row: Skill, signal: AbortSignal) {
    const data = await request<SkillDetail>(skillURL(row), 'GET', undefined, signal)
    const current = checkSkill(data.skill)
    if (row.id !== current.id || (!data.draft && !data.published) ||
      current.has_draft !== !!data.draft || !!current.version_id !== !!data.published) {
      throw new ApiError('技能版本不完整，请重新加载。')
    }
    for (const content of [data.draft, data.published]) {
      if (!content) continue
      if (![content.name, content.description, content.body].every(v => typeof v === 'string') ||
        (content.files != null && (typeof content.files !== 'object' || Array.isArray(content.files) ||
          Object.values(content.files).some(v => typeof v !== 'string'))) ||
        (content.required_tool_ids != null && (!Array.isArray(content.required_tool_ids) ||
          content.required_tool_ids.some(id => typeof id !== 'string')))) {
        throw new ApiError('无法读取技能内容，请重新加载。')
      }
      content.files ??= {}
    }
    return data
  },
  save: (content: SkillContent, row?: Skill) => row
    ? request<Skill>(skillURL(row), 'PUT', { ...content, revision: row.revision })
    : request<Skill>('/skills', 'POST', content),
  upload(file: File) {
    const body = new FormData()
    body.append('file', file)
    return request<Skill>('/skills/import', 'POST', body)
  },
  publish: (row: Skill) => request<Skill>(skillURL(row) + '/publish', 'POST', { revision: row.revision }),
  toggle: (row: Skill) => request<Skill>(skillURL(row) + '/enabled', 'PUT', { revision: row.revision, enabled: !row.enabled }),
  archive: (row: Skill) => request<Skill>(skillURL(row) + '?revision=' + row.revision, 'DELETE'),
}

const connections = '/mcp/connections'
const connectionURL = (row: Connection) => connections + '/' + encodeURIComponent(row.id)

export const mcp = {
  async list(signal: AbortSignal) {
    const data = await request<{ connections: Connection[] }>(connections, 'GET', undefined, signal)
    return (data.connections ?? []).map(row => {
      check(row)
      if (!['service', 'personal'].includes(row.auth_mode) || typeof row.endpoint !== 'string' ||
        typeof row.credential_configured !== 'boolean' || (row.tools ?? []).some(tool =>
          !tool?.id || typeof tool.id !== 'string' || typeof tool.name !== 'string' ||
          !Object.keys(policies).includes(tool.policy) || !Object.keys(effects).includes(tool.effect) ||
          typeof tool.enabled !== 'boolean')) throw new ApiError('无法核对系统 MCP 服务信息，请重新加载。')
      return { ...row, tools: row.tools ?? [] }
    })
  },
  save: (input: ConnectionInput, row?: Connection) => row
    ? request<Connection>(connectionURL(row), 'PUT', { ...input, revision: row.revision })
    : request<Connection>(connections, 'POST', input),
  credential: (row: Connection, token: string) =>
    request<Connection>(connectionURL(row) + '/credential', 'PUT', { token, revision: row.revision }),
  test: (row: Connection, signal: AbortSignal) =>
    request<{ tool_count: number }>(connectionURL(row) + '/test', 'POST', { revision: row.revision }, signal),
  async preview(row: Connection, signal: AbortSignal) {
    const data = await request<Preview>(connectionURL(row) + '/preview', 'POST', { revision: row.revision }, signal)
    if (!data || !/^[a-f0-9]{64}$/i.test(data.preview_id) || !Number.isSafeInteger(data.unchanged) ||
      [data.added, data.changed, data.removed].some(names => names != null &&
        (!Array.isArray(names) || names.some(name => typeof name !== 'string')))) {
      throw new ApiError('无法核对工具变化，请重新加载。')
    }
    return { ...data, added: data.added ?? [], changed: data.changed ?? [], removed: data.removed ?? [] }
  },
  sync: (row: Connection, preview: Preview) =>
    request<Connection>(connectionURL(row) + '/sync', 'POST', { revision: row.revision, preview_id: preview.preview_id }),
  configure: (row: Connection, tool: Tool, policy: ToolPolicy) =>
    request<Connection>(connectionURL(row) + '/tools/' + encodeURIComponent(tool.id), 'PUT', { ...policy, revision: row.revision }),
}
