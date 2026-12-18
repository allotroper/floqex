import { api, type ApiResponse } from './client'

export type SkillScope = 'personal' | 'workspace' | 'builtin'
export type DraftScope = Exclude<SkillScope, 'builtin'>
export interface Skill {
  id: string
  scope: SkillScope
  source: 'manual' | 'agent' | 'import' | 'builtin'
  revision: number
  enabled: boolean
  version_id: string
  name: string
  description: string
  has_draft: boolean
  required_tool_ids?: string[]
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
  published?: SkillContent
  draft?: SkillContent
}
export interface SkillReferences {
  items: {
    app_id: string
    name: string
    mode: 'workflow' | 'harness'
    draft: boolean
    published: boolean
    owned: boolean
  }[]
  truncated: boolean
}
export interface SkillCatalog {
  can_manage: boolean
  skills: Skill[]
}
export interface SkillBinding {
  skill_id: string
  version_id: string
  follow_latest?: boolean
  mode: 'on_demand' | 'always'
}

export const scopeLabels: Record<SkillScope, string> = {
  personal: '个人', workspace: '工作空间', builtin: '内置',
}
export const sourceLabels: Record<Skill['source'], string> = {
  agent: '智能体创建', builtin: '系统提供', manual: '手动创建', import: '文件导入',
}

const options = { timeout: 30000, skipErrorToast: true, skipSuccessToast: true }
const base = (workspaceId: string) => '/v1/workspace/' + encodeURIComponent(workspaceId) + '/skills'

function skill(row: Skill, id?: string) {
  if (!row || typeof row.id !== 'string' || !/^[1-9]\d*$/.test(row.id) || (id && id !== row.id) ||
    !validToolIDs(row.required_tool_ids ?? []) ||
    !Object.keys(scopeLabels).includes(row.scope) || !Object.keys(sourceLabels).includes(row.source) ||
    (row.scope === 'builtin') !== (row.source === 'builtin') ||
    typeof row.name !== 'string' || typeof row.description !== 'string' || typeof row.has_draft !== 'boolean' ||
    typeof row.enabled !== 'boolean' || typeof row.version_id !== 'string' || (row.enabled && !row.version_id) ||
    !Number.isSafeInteger(row.revision) || row.revision < 1) {
    throw new Error('无法核对技能信息，请刷新后重试')
  }
  return row
}

export function validToolIDs(ids: unknown) {
  return Array.isArray(ids) && ids.length <= 16 && new Set(ids).size === ids.length &&
    ids.every(id => typeof id === 'string' && /^[1-9]\d*$/.test(id))
}

function content(row?: SkillContent) {
  if (!row) return
  if (typeof row.name !== 'string' || typeof row.description !== 'string' || typeof row.body !== 'string' ||
    !validToolIDs(row.required_tool_ids ?? []) ||
    (row.files != null && (typeof row.files !== 'object' || Array.isArray(row.files) ||
      Object.values(row.files).some(value => typeof value !== 'string')))) {
    throw new Error('无法读取技能内容，请刷新后重试')
  }
  return { ...row, files: row.files ?? {}, required_tool_ids: row.required_tool_ids ?? [] }
}

export async function listSkills(workspaceId: string, signal?: AbortSignal): Promise<SkillCatalog> {
  const { data: { data } } = await api.get<ApiResponse<SkillCatalog>>(base(workspaceId), { ...options, signal })
  const skills = (data.skills ?? []).map(row => skill(row))
    .filter(row => row.scope !== 'builtin' || (row.enabled && !row.has_draft))
  return { can_manage: data.can_manage === true, skills }
}

export function skillsApi(workspaceId: string) {
  const list = base(workspaceId)
  const path = (row: Skill) => list + '/' + encodeURIComponent(row.id)
  return {
    async detail(row: Skill, signal: AbortSignal): Promise<SkillDetail> {
      const { data: { data } } = await api.get<ApiResponse<SkillDetail>>(path(row), { ...options, signal })
      const result = skill(data.skill, row.id)
      const published = content(data.published)
      const draft = content(data.draft)
      if (result.scope !== row.scope || (result.scope === 'builtin' && (!result.enabled || draft)) ||
        (!published && !draft) || (!!result.version_id !== !!published) || (!!result.has_draft !== !!draft)) {
        throw new Error('技能版本不完整，请重新加载')
      }
      return { skill: result, published, draft }
    },
    async references(row: Skill, signal: AbortSignal): Promise<SkillReferences> {
      const { data: { data } } = await api.get<ApiResponse<SkillReferences>>(path(row) + '/references', { ...options, signal })
      const items = data.items ?? []
      if (!Array.isArray(items) || typeof data.truncated !== 'boolean' || items.some(ref => !ref ||
        typeof ref.app_id !== 'string' || !/^[1-9]\d*$/.test(ref.app_id) ||
        typeof ref.name !== 'string' || !['workflow', 'harness'].includes(ref.mode) ||
        typeof ref.owned !== 'boolean' || typeof ref.draft !== 'boolean' || typeof ref.published !== 'boolean' ||
        (!ref.published && !ref.draft) || (!ref.owned && ref.draft))) {
        throw new Error('无法核对引用信息，请重试')
      }
      return { items, truncated: data.truncated }
    },
    async save(scope: DraftScope, value: SkillContent, row?: Skill) {
      const draft = { ...value, required_tool_ids: value.required_tool_ids ?? [] }
      const { data } = row
        ? await api.put<ApiResponse<Skill>>(path(row), { ...draft, revision: row.revision }, options)
        : await api.post<ApiResponse<Skill>>(list, { ...draft, scope }, options)
      return skill(data.data, row?.id)
    },
    async upload(scope: DraftScope, file: File) {
      const body = new FormData()
      body.append('scope', scope)
      body.append('file', file)
      const request = { ...options, headers: { 'Content-Type': 'multipart/form-data' } }
      const { data } = await api.post<ApiResponse<Skill>>(list + '/import', body, request)
      return skill(data.data)
    },
    async publish(row: Skill) {
      const { data } = await api.post<ApiResponse<Skill>>(path(row) + '/publish', { revision: row.revision }, options)
      return skill(data.data, row.id)
    },
    async enable(row: Skill, enabled: boolean) {
      const { data } = await api.put<ApiResponse<Skill>>(path(row) + '/enabled', { revision: row.revision, enabled }, options)
      return skill(data.data, row.id)
    },
    async archive(row: Skill) {
      const { data } = await api.delete<ApiResponse<Skill>>(path(row), { ...options, params: { revision: row.revision } })
      return skill(data.data, row.id)
    },
    async submit(row: Skill) {
      const { data } = await api.post<ApiResponse<Skill>>(path(row) + '/submit', { revision: row.revision }, options)
      return skill(data.data)
    },
    async revoke(row: Skill) {
      await api.delete(path(row) + '/script-grants', options)
    },
  }
}
