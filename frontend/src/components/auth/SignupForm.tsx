import { useMemo, useRef } from 'react'
import type { FormEvent } from 'react'

type Props = {
  step: 1 | 2
  verifyEmail: boolean
  email: string
  name: string
  password: string
  passwordConfirm: string
  verifyCode: string
  captchaAnswer: string
  captchaImage: string
  captchaImgSrc: string
  countdown: number
  loading: boolean
  error: string
  onEmailChange: (v: string) => void
  onNameChange: (v: string) => void
  onPasswordChange: (v: string) => void
  onPasswordConfirmChange: (v: string) => void
  onVerifyCodeChange: (v: string) => void
  onCaptchaAnswerChange: (v: string) => void
  onRefreshCaptcha: () => void
  onResendEmailCode: () => void
  onBackToForm: () => void
  onSubmit: (e: FormEvent) => void
  onSwitchToLogin: () => void
}

export default function SignupForm({
  step,
  verifyEmail,
  email,
  name,
  password,
  passwordConfirm,
  verifyCode,
  captchaAnswer,
  captchaImage,
  captchaImgSrc,
  countdown,
  loading,
  error,
  onEmailChange,
  onNameChange,
  onPasswordChange,
  onPasswordConfirmChange,
  onVerifyCodeChange,
  onCaptchaAnswerChange,
  onRefreshCaptcha,
  onResendEmailCode,
  onBackToForm,
  onSubmit,
  onSwitchToLogin,
}: Props) {
  const otpRefs = useRef<Array<HTMLInputElement | null>>([])

  const otpDigits = useMemo(() => {
    const clean = (verifyCode || '').replace(/\D/g, '').slice(0, 6)
    return Array.from({ length: 6 }, (_, i) => clean[i] ?? '')
  }, [verifyCode])

  const setOtpDigit = (index: number, next: string) => {
    const digit = (next ?? '').replace(/\D/g, '').slice(-1)
    const arr = [...otpDigits]
    arr[index] = digit
    onVerifyCodeChange(arr.join(''))
    if (digit && index < 5) otpRefs.current[index + 1]?.focus()
  }

  const handleOtpPaste = (text: string) => {
    const clean = (text ?? '').replace(/\D/g, '').slice(0, 6)
    if (!clean) return
    onVerifyCodeChange(clean)
    const nextIndex = Math.min(clean.length, 6) - 1
    otpRefs.current[Math.max(0, nextIndex)]?.focus()
  }

  const captcha = (
    <div className="form-group captcha-group">
      <label>图形验证码</label>
      <div className="captcha-row">
        {captchaImage && (
          <img src={captchaImgSrc} alt="验证码" className="captcha-img" onClick={onRefreshCaptcha} />
        )}
        <input
          type="text"
          value={captchaAnswer}
          onChange={(e) => onCaptchaAnswerChange(e.target.value)}
          placeholder="请输入图形验证码"
          required={step === 1}
          maxLength={6}
        />
        <button type="button" onClick={onRefreshCaptcha} className="refresh-captcha">
          刷新
        </button>
      </div>
    </div>
  )

  return (
    <>
      {step === 1 ? (
        <>
          <form onSubmit={onSubmit}>
            <div className="form-group">
              <label htmlFor="signupEmail">邮箱</label>
              <input
                id="signupEmail"
                maxLength={30}
                type="email"
                value={email}
                onChange={(e) => onEmailChange(e.target.value)}
                placeholder="请输入邮箱"
                required
              />
            </div>
            <div className="form-group">
              <label htmlFor="signupName">用户名</label>
              <input
                id="signupName"
                pattern="[a-zA-Z0-9]{3,20}"
                title="3–20 位英文或数字"
                type="text"
                value={name}
                onChange={(e) => onNameChange(e.target.value)}
                placeholder="3-20 位英文或数字"
                required
              />
            </div>
            <div className="form-group">
              <label htmlFor="signupPassword">密码</label>
              <input
                id="signupPassword"
                type="password"
                value={password}
                onChange={(e) => onPasswordChange(e.target.value)}
                placeholder="至少 6 位"
                required
                minLength={6}
              />
            </div>
            <div className="form-group">
              <label htmlFor="signupPasswordConfirm">确认密码</label>
              <input
                id="signupPasswordConfirm"
                type="password"
                value={passwordConfirm}
                onChange={(e) => onPasswordConfirmChange(e.target.value)}
                placeholder="再次输入密码"
                required
                minLength={6}
              />
            </div>
            {(!verifyEmail || countdown === 0) && captcha}
            {error && <div className="error-msg">{error}</div>}
            <button type="submit" disabled={loading} className="submit-btn">
              {loading ? '处理中...' : !verifyEmail ? '注册' : countdown > 0 ? '继续验证邮箱' : '发送验证码'}
            </button>
          </form>
        </>
      ) : (
        <>
          <form onSubmit={onSubmit}>
            <p className="auth-explanation">六位验证码已发送至 {email}，请查收邮件。</p>
            <div className="form-group">
              <label>邮箱验证码</label>
              <div className="otp-row" onPaste={(e) => handleOtpPaste(e.clipboardData.getData('text'))}>
                {otpDigits.map((d, i) => (
                  <input
                    key={i}
                    ref={(el) => {
                      otpRefs.current[i] = el
                    }}
                    className="otp-input"
                    inputMode="numeric"
                    pattern="[0-9]*"
                    maxLength={1}
                    value={d}
                    onChange={(e) => setOtpDigit(i, e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Backspace' && !otpDigits[i] && i > 0) otpRefs.current[i - 1]?.focus()
                    }}
                    aria-label={`验证码第 ${i + 1} 位`}
                  />
                ))}
              </div>
              {countdown === 0 && (
                <>
                  <p className="captcha-hint">如需重新发送，请填写下方图形验证码。</p>
                  {captcha}
                </>
              )}
              <div className="otp-actions">
                <button type="button" className="send-code-btn" onClick={onResendEmailCode} disabled={countdown > 0 || loading}>
                  {countdown > 0 ? `${countdown}s 后重发` : '重新发送验证码'}
                </button>
                <button type="button" className="btn-link" disabled={loading} onClick={onBackToForm}>
                  返回修改信息
                </button>
              </div>
            </div>
            {error && <div className="error-msg">{error}</div>}
            <button type="submit" disabled={loading} className="submit-btn">
              {loading ? '注册中...' : '注册'}
            </button>
          </form>
        </>
      )}

      <div className="auth-switch">
        <span className="auth-switch-muted">已有账号？</span>{' '}
        <button type="button" className="auth-switch-link" disabled={loading} onClick={onSwitchToLogin}>
          返回登录
        </button>
      </div>
    </>
  )
}

