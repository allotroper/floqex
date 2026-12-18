import { useEffect, useState, type ComponentProps, type ReactNode } from 'react'
import { CheckCircle2, CircleAlert, Eye, EyeOff, LoaderCircle } from 'lucide-react'

export function Brand() {
  return <div className="brand"><img src="/floqex.svg" alt="" />Floqex<span>管理后台</span></div>
}

export function Message({ children, success = false }: { children?: ReactNode; success?: boolean }) {
  if (!children) return null
  const Icon = success ? CheckCircle2 : CircleAlert
  return <div className={'message ' + (success ? 'success' : 'error')} role={success ? 'status' : 'alert'}>
    <Icon size={17} /> <span>{children}</span>
  </div>
}

export function useNotice() {
  const [message, setMessage] = useState('')
  useEffect(() => {
    if (!message) return
    const timer = window.setTimeout(() => setMessage(''), 3000)
    return () => window.clearTimeout(timer)
  }, [message])
  return [message && <div className="toast"><Message success>{message}</Message></div>, setMessage] as const
}

export function LoadState({ error, retry }: { error?: string; retry: () => void }) {
  return <div className="load-state">
    {error ? <><Message>{error}</Message><button type="button" onClick={retry}>重新加载</button></> :
      <div role="status"><LoaderCircle className="spin" size={18} /> 正在加载…</div>}
  </div>
}

export function Password({ label, ...props }: ComponentProps<'input'> & { label: string }) {
  const [visible, setVisible] = useState(false)
  return <div className="field">
    <label htmlFor={props.id}>{label}</label>
    <div className="secret">
      <input {...props} type={visible ? 'text' : 'password'} />
      <button type="button" className="plain" aria-label={visible ? '隐藏密码' : '显示密码'}
        aria-pressed={visible} onClick={() => setVisible(!visible)}>
        {visible ? <EyeOff size={17} /> : <Eye size={17} />}
      </button>
    </div>
  </div>
}

export function Toggle({ title, hint, value, change, id, disabled = false }: {
  title: string
  hint: string
  value: boolean
  change: (next: boolean) => void
  id?: string
  disabled?: boolean
}) {
  return <label id={id} tabIndex={id ? -1 : undefined} className={'toggle ' + (disabled ? 'inactive' : '')}>
    <span><strong>{title}</strong><small>{hint}</small></span>
    <input role="switch" type="checkbox" aria-label={title} checked={value}
      onChange={e => change(e.target.checked)} disabled={disabled} />
  </label>
}
