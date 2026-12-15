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

export interface Settings {
  initialized: boolean
  revision: number
  registration_enabled: boolean
  email_verification_required: boolean
  mail: Mail
}

export interface User {
  id: string
  name: string
  email: string
  created_at: string
  disabled: boolean
  must_change_password: boolean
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

export async function request<T>(path: string, method = 'GET', body?: unknown): Promise<T> {
  const token = sessionStorage.getItem(sessionKey)
  const response = await fetch('/api/admin/v1' + path, {
    method,
    headers: {
      ...(body !== undefined && { 'Content-Type': 'application/json' }),
      ...(token && { Authorization: 'Bearer ' + token }),
    },
    body: body !== undefined ? JSON.stringify(body) : undefined,
    cache: 'no-store',
  })
  if (response.status === 401 && token && token === sessionStorage.getItem(sessionKey)) {
    sessionStorage.removeItem(sessionKey)
    window.dispatchEvent(new Event(expiredEvent))
  }
  const result = await response.json()
  if (!response.ok || result.status !== 0) {
    throw new ApiError(result.message || '操作失败，请重试。', result.code, response.status)
  }
  return result.data
}
