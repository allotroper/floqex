import axios from 'axios'
import { showToast } from '@/utils/toast'

declare module 'axios' {
  interface AxiosRequestConfig {
    skipSuccessToast?: boolean
    skipErrorToast?: boolean
  }
}

const API_BASE = import.meta.env.VITE_API_BASE ?? '/api'

function endSession(authorization?: string) {
  const token = localStorage.getItem('token')
  // A slow response from a previous login must not clear a newer session.
  if (!token || authorization !== `Bearer ${token}`) return
  localStorage.removeItem('token')
  window.location.replace('/login')
}

/** Streaming requests cannot use the normal JSON interceptor. */
export async function postStream(path: string, body: unknown, signal?: AbortSignal) {
  const token = localStorage.getItem('token')
  const authorization = token ? `Bearer ${token}` : undefined
  const response = await fetch(`${API_BASE}${path}`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      ...(authorization ? { Authorization: authorization } : {}),
    },
    body: JSON.stringify(body),
    signal,
  })
  if (response.status === 401) endSession(authorization)
  return response
}

export const api = axios.create({
  baseURL: API_BASE,
  headers: {
    'Content-Type': 'application/json',
  },
})

api.interceptors.request.use((config) => {
  const token = localStorage.getItem('token')
  if (token) {
    config.headers.Authorization = `Bearer ${token}`
  }
  return config
})

api.interceptors.response.use(
  (res) => {
    const data = res?.data
    const message = typeof data?.message === 'string' ? data.message.trim() : ''
    if (data && data.status != null && Number(data.status) !== 0) {
      if (!res.config.skipErrorToast) showToast(message || '请求异常', 'error')
      const err = Object.assign(new Error(message || '请求异常'), {
        response: { data },
        __toastShown: !res.config.skipErrorToast,
      })
      return Promise.reject(err)
    }
    const skipSuccessToast = res.config.skipSuccessToast
    if (!skipSuccessToast && data && Number(data.status) === 0 && message) {
      showToast(message, 'success')
    }
    return res
  },
  (err) => {
    if (err.response?.status === 401 || err.response?.data?.status === 999) {
      endSession(err.config?.headers?.Authorization)
    } else if (err.response?.data?.code === 'SETUP_REQUIRED' && err.config?.url !== '/v1/meta/bootstrap') {
      window.location.reload()
    }
    const msg = err.response?.data?.message
    if (window.location.pathname !== '/login' && !err.config?.skipErrorToast && !err.__toastShown && typeof msg === 'string' && msg.trim()) {
      showToast(msg.trim(), 'error')
    }
    return Promise.reject(err)
  }
)

export function getApiErrorMessage(err: unknown, fallback = '请求失败'): string {
  if (err && typeof err === 'object' && 'response' in err) {
    const axErr = err as { response?: { data?: { message?: string; errors?: Record<string, string[]> } } }
    const data = axErr.response?.data
    const msgTrimmed = typeof data?.message === 'string' ? data.message.trim() : ''
    const errors = data?.errors
    const flat =
      errors && typeof errors === 'object'
        ? Object.values(errors)
            .flat()
            .map((x) => String(x).trim())
            .filter(Boolean)
        : []
        
    if (msgTrimmed && flat.length) {
      const msgLines = new Set(msgTrimmed.split(/\n/).map((s) => s.trim()).filter(Boolean))
      const extra = flat.filter((line) => !msgLines.has(line))
      if (!extra.length) return msgTrimmed.replace(/\n/g, ' ')
      return [msgTrimmed.replace(/\n/g, ' '), ...extra].join(' ')
    }
    if (msgTrimmed) return msgTrimmed.replace(/\n/g, ' ')
    if (flat.length) return flat.join('；')
  }
  if (err instanceof Error && err.message) return err.message
  return fallback
}

export interface ApiResponse<T = unknown> {
  status: number
  message: string
  data: T
}
