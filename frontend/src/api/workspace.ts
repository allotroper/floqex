import type { ChatAttachment, AttachmentRef, FileLimits } from './chatAttachments'
import { api, postStream, type ApiResponse } from './client'
import type { ProviderModelType } from './provider'

export type AgentMode = 'harness' | 'workflow'

interface ResourceListOptions {
  q?: string
  sort?: 'created_at' | 'updated_at'
  signal?: AbortSignal
}

export interface AppListOptions extends ResourceListOptions {
  mode?: AgentMode
}

export interface DatasetListOptions extends ResourceListOptions {
  status?: 'ready' | 'unready'
}

export interface App {
  created_at?: string
  id: string
  name: string
  mode: string
  description?: string
  workspace_id: string
  updated_at?: string
  updatedAt?: string
  creator_name?: string
}

export interface AppReleaseInfo {
  id?: string
  workspace_id?: string
  app_id?: string
  mode?: string
  version_id?: string
  last_release_at?: string
  override_configs?: unknown
}

export interface ReleasedApp extends App {
  chat_images_enabled?: boolean
  accepts_images?: boolean
  accepts_files?: boolean
  accepts_documents?: boolean
  file_limits?: FileLimits
  app_id: string
  mode: string
  execution_mode?: string
  last_release_at?: string
  override_configs?: unknown
}

export interface PlazaChatConversation {
  id: string
  workspace_id: string
  app_id: string
  app_release_id?: string
  title: string
  mode?: string
  inputs?: Record<string, unknown> | null
  last_message_at?: string
  created_at?: string
  updated_at?: string
}

export interface PlazaChatMessage {
  attachments?: ChatAttachment[]
  id: string
  run_id?: string
  include_steps?: boolean
  conversation_id?: string
  role: string
  content: string
  created_at?: string
}

export interface PlazaConversationsData {
  conversations: PlazaChatConversation[]
  pager?: Pager
}

export interface PlazaConversationDetailData {
  conversation: PlazaChatConversation
  messages: PlazaChatMessage[]
  has_more?: boolean
}

export interface Dataset {
  dataset_type?: 'document' | 'image'
  created_at?: string
  id: string
  name: string
  workspace_id: string
  indexing_method?: 'expensive'
  updated_at?: string
  updatedAt?: string
  document_count?: number
  creator_name?: string
}

export interface ProviderModel {
  id: string
  provider_id: string
  model_name: string
  model_type: string
  supports_vision?: boolean
  configs?: Record<string, unknown>
  is_available: boolean
  created_at?: string
  updated_at?: string
}

export interface Provider {
  id: string
  workspace_id: string
  provider_name: string
  remark: string
  is_available: boolean
  secret_config?: Record<string, unknown>
  models?: ProviderModel[]
  created_at?: string
  updated_at?: string
}

export interface WorkspaceInviteCode {
  id: string
  workspace_id: string
  code: string
  created_by: string
  expired_at?: string | null
  max_uses?: number
  used_count?: number
  created_at?: string
}

export interface WorkspaceInviteRecord {
  id: string
  workspace_id: string
  invite_code_id: string
  inviter_id: string
  invitee_id: string
  inviter_email?: string
  invitee_email?: string
  status: string
  created_at?: string
}

export interface WorkspaceMember {
  user_id: string
  name: string
  email?: string
  role: 'manager' | 'member' | string
  joined_at?: string
}

/** POST /v1/workspace/join 成功时 data 为所加入的工作空间 */
export interface JoinedWorkspacePayload {
  id: string
  name: string
  type?: string
}

interface AppsData {
  apps: (App & { published: boolean })[]
  pager?: Pager
}

interface ReleasedAppsData {
  apps: ReleasedApp[]
}

export interface Pager {
  CurrentPage: number
  PerPage: number
  TotalPage: number
  TotalCount: number
}

interface DatasetsData {
  datasets: (Dataset & { searchable: boolean })[]
  pager?: Pager
}

export type CreateAppBody = {
  name: string
  description?: string
} & (
  | { mode: 'normal' }
  | { mode: 'workflow'; workflow_template?: 'knowledge_qa' | 'full_conversation' | 'summary' }
  | { mode: 'harness'; harness_template?: 'meeting_notes' | 'proposal_review' | 'copywriting' }
)

export interface UpdateAppBody {
  name: string
  description?: string
}

export const workspaceApi = {
  getApps: (workspaceId: string, page = 1, perPage = 10, options?: AppListOptions) =>
    api.get<ApiResponse<AppsData>>(`/v1/workspace/${workspaceId}/apps`, {
      params: { page, per_page: perPage, mode: options?.mode, q: options?.q?.trim() || undefined, sort: options?.sort },
      signal: options?.signal,
      skipErrorToast: true,
    }),

  getApp: (workspaceId: string, appId: string) =>
    api.get<ApiResponse<App>>(`/v1/workspace/${workspaceId}/apps/${appId}`),

  getAppRelease: (workspaceId: string, appId: string, signal: AbortSignal) =>
    api.get<ApiResponse<AppReleaseInfo>>(
      `/v1/workspace/${encodeURIComponent(workspaceId)}/apps/${encodeURIComponent(appId)}/release`,
      { signal, skipSuccessToast: true, skipErrorToast: true, timeout: 20000 },
    ),

  createApp: (workspaceId: string, body: CreateAppBody) =>
    api.post<ApiResponse<App>>(`/v1/workspace/${workspaceId}/apps`, body, { skipErrorToast: true }),

  updateApp: (workspaceId: string, appId: string, body: UpdateAppBody) =>
    api.put<ApiResponse<App>>(`/v1/workspace/${workspaceId}/apps/${appId}`, body),

  deleteApp: (workspaceId: string, appId: string) =>
    api.delete<ApiResponse<unknown>>(`/v1/workspace/${workspaceId}/apps/${appId}`),

  getReleasedApps: (workspaceId: string, signal?: AbortSignal) =>
    api.get<ApiResponse<ReleasedAppsData>>(`/v1/plaza/workspace/${workspaceId}/apps/released`, {
      signal, skipErrorToast: !!signal,
    }),

  listPlazaConversations: (workspaceId: string, appId: string, page = 1, perPage = 15, signal?: AbortSignal) =>
    api.get<ApiResponse<PlazaConversationsData>>(
      `/v1/plaza/workspace/${workspaceId}/apps/${appId}/conversations`,
      { params: { page, per_page: perPage }, skipSuccessToast: true, skipErrorToast: true, signal },
    ),

  getPlazaConversation: (
    workspaceId: string,
    appId: string,
    conversationId: string,
    opts?: { before_id?: string; per_page?: number },
  ) =>
    api.get<ApiResponse<PlazaConversationDetailData>>(
      `/v1/plaza/workspace/${workspaceId}/apps/${appId}/conversations/${conversationId}`,
      {
        skipErrorToast: true,
        params: {
          per_page: opts?.per_page ?? 30,
          ...(opts?.before_id ? { before_id: opts.before_id } : {}),
        },
      },
    ),

  runReleasedApp: (workspaceId: string, appId: string, body: { query: string; conversation_id?: string; inputs?: Record<string, unknown>; attachments?: AttachmentRef[] }, signal?: AbortSignal) =>
    postStream(`/v1/plaza/workspace/${workspaceId}/apps/${appId}/run`, body, signal),

  getDatasets: (workspaceId: string, page = 1, perPage = 10, options?: DatasetListOptions) =>
    api.get<ApiResponse<DatasetsData>>(`/v1/workspace/${workspaceId}/datasets`, {
      params: { page, per_page: perPage, status: options?.status, q: options?.q?.trim() || undefined, sort: options?.sort },
      signal: options?.signal,
      skipErrorToast: options !== undefined,
    }),

  getProviders: (workspaceId: string, options?: { model_type?: ProviderModelType; signal?: AbortSignal }) =>
    api.get<ApiResponse<Provider[]>>(`/v1/workspace/${workspaceId}/providers`, {
      params: { model_type: options?.model_type }, signal: options?.signal, skipErrorToast: !!options?.signal,
    }),

  getInviteCode: (workspaceId: string) =>
    api.get<ApiResponse<WorkspaceInviteCode>>(`/v1/workspace/${workspaceId}/invite-code`),

  getInviteRecords: (workspaceId: string) =>
    api.get<ApiResponse<{ invite_records: WorkspaceInviteRecord[] }>>(`/v1/workspace/${workspaceId}/invite-records`),

  joinWorkspace: (code: string) =>
    api.post<ApiResponse<JoinedWorkspacePayload>>(`/v1/workspace/join`, { code }),

  getMembers: (workspaceId: string, page = 1, perPage = 10, name = '') =>
    api.get<ApiResponse<{ members: WorkspaceMember[]; pager?: Pager; my_role?: string }>>(`/v1/workspace/${workspaceId}/members`, {
      params: { page, per_page: perPage, name },
    }),

  removeMember: (workspaceId: string, userId: string) =>
    api.delete<ApiResponse<unknown>>(`/v1/workspace/${workspaceId}/members/${userId}`),

  leaveWorkspace: (workspaceId: string) =>
    api.post<ApiResponse<unknown>>(`/v1/workspace/${workspaceId}/leave`),
}
