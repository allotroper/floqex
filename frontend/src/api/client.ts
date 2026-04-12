import axios from 'axios'
import { showToast } from '@/utils/toast'

const API_BASE = import.meta.env.VITE_API_BASE ?? '/api'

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
      showToast(message || '请求异常', 'error')
      const err = Object.assign(new Error(message || '请求异常'), {
        response: { data },
        __toastShown: true,
      })
      return Promise.reject(err)
    }
    const skipSuccessToast = Boolean((res.config as { skipSuccessToast?: boolean }).skipSuccessToast)
    if (!skipSuccessToast && data && Number(data.status) === 0 && message) {
      showToast(message, 'success')
    }
    return res
  },
  (err) => {
    const isAuthPage = typeof window !== 'undefined' && window.location.pathname === '/login'
    if (!isAuthPage && (err.response?.status === 401 || err.response?.data?.status === 999)) {
      localStorage.removeItem('token')
      window.location.href = '/login'
    }
    const msg = err.response?.data?.message
    if (!err.__toastShown && typeof msg === 'string' && msg.trim()) {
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
