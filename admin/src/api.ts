export interface Account {
  username: string
  must_change_password: boolean
  initialized: boolean
}
export type LoginResult = Account & { token: string }

export interface Mail {
  source: 'environment' | 'database' | 'disabled'
  host: string
  port: number
  username: string
  password_set: boolean
  from_address: string
  from_name: string
}

export interface ServerConfig {
  url: string
  api_prefix: string
}

export interface Settings {
  initialized: boolean
  revision: number
  registration_enabled: boolean
  email_verification_required: boolean
  mail: Mail
  server?: ServerConfig
}

export interface User {
  id: string
  name: string
  email: string
  created_at: string
  disabled: boolean
  must_change_password: boolean
}

export interface FilePolicy {
  revision: number
  max_file_size_mb: number
  chunk_size_mb: number
  file_limits?: { max_bytes: number; max_total_bytes: number; max_files: number }
  chat_image_retention_days: number
  chat_images_enabled: boolean
  chat_images_workspaces: string[]
  chat_images_source: 'environment' | 'admin'
  readonly chat_image_workspace_names?: Record<string, string>
}

// A change in image access must include both the switch and the scope.
// Omitting the pair keeps an environment-provided policy under its existing owner.
export type FilePolicyInput = Omit<FilePolicy, 'chat_images_source' | 'chat_images_enabled' | 'chat_images_workspaces' | 'chat_image_workspace_names'> & (
  | Pick<FilePolicy, 'chat_images_enabled' | 'chat_images_workspaces'>
  | { chat_images_enabled?: never; chat_images_workspaces?: never }
)

export interface ManagedFile {
  id: string
  type?: 'datasets' | 'image' | 'document' | 'file'
  origin?: 'debug' | 'plaza' | 'api'
  status?: 'pending' | 'bound'
  expires_at?: string
  name: string
  extension: string
  file_size: number
  workspace_id: string
  workspace_name: string
  user_id: string
  user_name: string
  created_at: string | null
  archived: boolean
}

export interface FileWorkspace {
  id: string
  name: string
}

export interface FileList {
  items: ManagedFile[]
  total: number
  total_bytes: number
}

export const sessionKey = 'floqex.admin.session'
export const expiredEvent = 'floqex-admin-expired'

export class ApiError extends Error {
  constructor(message: string, readonly code?: string, readonly status?: number) {
    super(message)
  }
}

export function errorText(error: unknown) {
  return error instanceof ApiError ? error.message : '暂时无法连接管理服务，请稍后重试。'
}

async function send(path: string, method: string, body?: unknown, signal?: AbortSignal) {
  const token = sessionStorage.getItem(sessionKey)
  const multipart = body instanceof FormData
  const response = await fetch('/api/admin/v1' + path, {
    method,
    headers: {
      ...(body !== undefined && !multipart && { 'Content-Type': 'application/json' }),
      ...(token && { Authorization: 'Bearer ' + token }),
    },
    body: multipart ? body : body !== undefined ? JSON.stringify(body) : undefined,
    cache: 'no-store',
    signal,
  })
  if (response.status === 401 && token && token === sessionStorage.getItem(sessionKey)) {
    sessionStorage.removeItem(sessionKey)
    window.dispatchEvent(new Event(expiredEvent))
  }
  return response
}

export async function request<T>(path: string, method = 'GET', body?: unknown, signal?: AbortSignal): Promise<T> {
  const response = await send(path, method, body, signal)
  const result = await response.json()
  if (!response.ok || result.status !== 0) {
    throw new ApiError(result.message || '操作失败，请重试。', result.code, response.status)
  }
  return result.data
}

export const filesApi = {
  list: (params: URLSearchParams, signal: AbortSignal) =>
    request<FileList>('/files?' + params, 'GET', undefined, signal),
  workspaces: (keyword: string, page: number, pageSize: number, signal: AbortSignal) =>
    request<{ items: FileWorkspace[]; total: number }>('/files/workspaces?' + new URLSearchParams({
      keyword, page: String(page), per_page: String(pageSize),
    }), 'GET', undefined, signal),
  rename: (id: string, name: string) => request('/files/' + encodeURIComponent(id) + '/name', 'PUT', { name }),
  archive: (id: string, archived: boolean) => request('/files/' + encodeURIComponent(id) + '/archive', 'PUT', { archived }),
  async download(id: string, signal: AbortSignal) {
    const response = await send('/files/' + encodeURIComponent(id) + '/download', 'GET', undefined, signal)
    if (!response.ok || !/^attachment\b/i.test(response.headers.get('Content-Disposition') ?? '')) {
      const result = await response.json().catch(() => null)
      throw new ApiError(result?.message || '下载失败，请稍后重试。', result?.code, response.status)
    }
    return response.blob()
  },
  settings: (signal: AbortSignal) => request<FilePolicy>('/settings/files', 'GET', undefined, signal),
  saveSettings: (policy: FilePolicyInput) => request<FilePolicy>('/settings/files', 'PUT', policy),
}
