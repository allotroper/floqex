import FloqexBrand from '@/components/FloqexBrand'
import type { ReactNode } from 'react'

type Props = {
  title: string
  onBrandClick?: () => void
  children: ReactNode
  footer?: ReactNode
}

export default function AuthShell({ title, onBrandClick, children, footer }: Props) {
  return (
    <div className="login-page">
      <div className="auth-shell">
        {onBrandClick ? (
          <button type="button" className="auth-brand" onClick={onBrandClick} aria-label="回到登录">
            <FloqexBrand className="auth-brand-inner" markClassName="auth-brand-mark" wordClassName="auth-brand-word" />
          </button>
        ) : (
          <FloqexBrand className="auth-brand auth-brand-static" markClassName="auth-brand-mark" wordClassName="auth-brand-word" />
        )}

        <div className="auth-head">
          <h1 className="auth-title">{title}</h1>
        </div>

        <div className="auth-card">{children}</div>

        {footer ? <div className="auth-foot">{footer}</div> : null}
      </div>
    </div>
  )
}

