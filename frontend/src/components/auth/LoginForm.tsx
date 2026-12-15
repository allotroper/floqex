import type { FormEvent } from 'react'

type Props = {
  email: string
  password: string
  captchaAnswer: string
  captchaImage: string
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
  captchaImage,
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
            type="password"
            value={password}
            onChange={(e) => onPasswordChange(e.target.value)}
            placeholder="请输入密码"
            required
            minLength={6}
          />
        </div>
        <div className="form-group captcha-group">
          <label>图形验证码</label>
          <div className="captcha-row">
            {captchaImage && <img src={captchaImgSrc} alt="验证码" className="captcha-img" onClick={onRefreshCaptcha} />}
            <input
              type="text"
              value={captchaAnswer}
              onChange={(e) => onCaptchaAnswerChange(e.target.value)}
              placeholder="请输入验证码"
              maxLength={6}
              required
            />
            <button type="button" onClick={onRefreshCaptcha} className="refresh-captcha">
              刷新
            </button>
          </div>
        </div>
        {error && <div className="error-msg">{error}</div>}
        <button type="submit" disabled={loading} className="submit-btn">
          {loading ? '登录中...' : '登录'}
        </button>
      </form>

      {onSwitchToSignup && (
        <div className="auth-switch">
          <span className="auth-switch-muted">新用户？</span>{' '}
          <button type="button" className="auth-switch-link" disabled={loading} onClick={onSwitchToSignup}>
            开始注册
          </button>
        </div>
      )}
    </>
  )
}

