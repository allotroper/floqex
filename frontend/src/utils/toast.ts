/** 用于在非 React 环境（如 API 拦截器）触发全局 Toast，直接操作 DOM，大框 + 对错图标，主题兼容 */
const TOAST_CONTAINER_ID = 'tf-toast-container'
const DISMISS_MS = 4500

const ICON_SUCCESS = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6L9 17l-5-5"/></svg>`
const ICON_ERROR = `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5" stroke-linecap="round" stroke-linejoin="round"><path d="M18 6L6 18"/><path d="M6 6l12 12"/></svg>`

function ensureContainer(): HTMLElement {
  let el = document.getElementById(TOAST_CONTAINER_ID)
  if (!el) {
    el = document.createElement('div')
    el.id = TOAST_CONTAINER_ID
    el.className = 'toast-container'
    el.setAttribute('role', 'alert')
    el.setAttribute('aria-live', 'assertive')
    document.body.appendChild(el)
  }
  return el
}

export type ToastType = 'success' | 'error'

export function showToast(message: string, type: ToastType = 'error') {
  const trimmed = typeof message === 'string' ? message.trim() : type === 'success' ? '操作成功' : '请求异常'
  if (typeof document === 'undefined' || !trimmed) return

  const container = ensureContainer()
  const box = document.createElement('div')
  box.className = `toast-box toast-box--${type}`
  box.setAttribute('aria-label', type === 'success' ? '成功' : '错误')

  const iconEl = document.createElement('div')
  iconEl.className = 'toast-box__icon'
  iconEl.innerHTML = type === 'success' ? ICON_SUCCESS : ICON_ERROR

  const textEl = document.createElement('div')
  textEl.className = 'toast-box__text'
  textEl.textContent = trimmed

  box.appendChild(iconEl)
  box.appendChild(textEl)
  container.appendChild(box)

  const timer = window.setTimeout(() => {
    window.clearTimeout(timer)
    if (box.parentNode === container) {
      container.removeChild(box)
    }
  }, DISMISS_MS)
}

export const TOAST_EVENT = 'app-toast'
