import type { ReactNode } from 'react'
import FloqexBrand from '@/components/FloqexBrand'
import './auth.css'

type Props = {
  title: string
  onBrandClick?: () => void
  children: ReactNode
  footer?: ReactNode
}

export default function AuthShell({ title, onBrandClick, children, footer }: Props) {
  return (
    <main className="login-page">
      <header className="auth-brand">
        {onBrandClick ? (
          <button type="button" onClick={onBrandClick} aria-label="回到登录">
            <FloqexBrand className="floqex-brand" />
          </button>
        ) : <FloqexBrand className="floqex-brand" />}
      </header>
      <section className="auth-card">
        <h1>{title}</h1>
        {children}
      </section>
      <div className="auth-foot">{footer}</div>
    </main>
  )
}
