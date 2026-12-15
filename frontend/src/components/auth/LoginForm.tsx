import CaptchaField from './CaptchaField'
import type { FormEvent } from 'react'

type Props = {
  email: string
  password: string
  captchaAnswer: string
  captchaImgSrc: string
  loading: boolean
  error: string
  onEmailChange: (v: string) => void
  onPasswordChange: (v: string) => void
  onCaptchaAnswerChange: (v: string) => void
  onRefreshCaptcha: () => void
  onSubmit: (e: FormEvent) => void
  onSwitchToSignup?: () => void
}

export default function LoginForm({
  email,
  password,
  captchaAnswer,
  captchaImgSrc,
  loading,
  error,
  onEmailChange,
  onPasswordChange,
  onCaptchaAnswerChange,
  onRefreshCaptcha,
  onSubmit,
  onSwitchToSignup,
}: Props) {
  return (
    <>
      <form onSubmit={onSubmit}>
        <div className="form-group">
          <label htmlFor="loginEmail">邮箱</label>
          <input
            id="loginEmail"
            autoComplete="username"
            type="email"
            value={email}
            onChange={(e) => onEmailChange(e.target.value)}
            placeholder="请输入邮箱"
            required
            minLength={4}
          />
        </div>
        <div className="form-group">
          <label htmlFor="password">密码</label>
          <input
            id="password"
            autoComplete="current-password"
            type="password"
            value={password}
            onChange={(e) => onPasswordChange(e.target.value)}
            placeholder="请输入密码"
            required
            minLength={6}
          />
        </div>
        <CaptchaField
          src={captchaImgSrc}
          value={captchaAnswer}
          onChange={onCaptchaAnswerChange}
          onRefresh={onRefreshCaptcha}
        />
        {error && <div className="error-msg" role="alert">{error}</div>}
        <button type="submit" disabled={loading} className="submit-btn">
          {loading ? '登录中...' : '登录'}
        </button>
      </form>

      {onSwitchToSignup && (
        <div className="auth-switch">
          <span className="auth-switch-muted">还没有账号？</span>{' '}
          <button type="button" className="auth-switch-link" disabled={loading} onClick={onSwitchToSignup}>
            注册账号
          </button>
        </div>
      )}
    </>
  )
}

