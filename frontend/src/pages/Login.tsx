import { useState, useEffect } from 'react'
import type { FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import { authApi } from '@/api/auth'
import type { Bootstrap } from '@/api/meta'
import { getApiErrorMessage } from '@/api/client'
import AuthShell from '@/components/auth/AuthShell'
import LoginForm from '@/components/auth/LoginForm'
import SignupForm from '@/components/auth/SignupForm'
import SiteFooter from '@/components/SiteFooter'

type Tab = 'password' | 'signup'
type SignupStep = 1 | 2

export default function Login({ settings, refresh }: { settings: Bootstrap; refresh: () => void }) {
  const { registration_enabled: registrationEnabled, email_verification_required: verifyEmail } = settings
  const { loginByPassword, signupByEmail, isAuthenticated } = useAuth()
  const navigate = useNavigate()
  const [tab, setTab] = useState<Tab>('password')
  const [signupStep, setSignupStep] = useState<SignupStep>(1)

  const [captchaId, setCaptchaId] = useState('')
  const [captchaAnswer, setCaptchaAnswer] = useState('')
  const [captchaImage, setCaptchaImage] = useState('')

  const [loginEmail, setLoginEmail] = useState('')
  const [password, setPassword] = useState('')

  const [signupEmail, setSignupEmail] = useState('')
  const [signupName, setSignupName] = useState('')
  const [signupPassword, setSignupPassword] = useState('')
  const [signupPasswordConfirm, setSignupPasswordConfirm] = useState('')
  const [signupVerifyCode, setSignupVerifyCode] = useState('')
  const [signupCountdown, setSignupCountdown] = useState(0)

  const [error, setError] = useState('')
  const [loading, setLoading] = useState(false)

  useEffect(() => {
    if (isAuthenticated) navigate('/', { replace: true })
  }, [isAuthenticated, navigate])

  useEffect(() => {
    if (!registrationEnabled) setTab('password')
    setSignupStep(1)
    setSignupCountdown(0)
    setSignupVerifyCode('')
  }, [registrationEnabled, verifyEmail])

  const fetchCaptcha = async () => {
    try {
      const { data } = await authApi.getCaptcha()
      if (data.status === 0 && data.data) {
        setCaptchaId(data.data.captcha_id)
        setCaptchaImage(data.data.captcha_image)
        setCaptchaAnswer('')
      }
    } catch (err) {
      setError(getApiErrorMessage(err, '获取验证码失败'))
    }
  }

  useEffect(() => {
    fetchCaptcha()
  }, [])

  useEffect(() => {
    if (signupCountdown <= 0) return
    const timer = setTimeout(() => setSignupCountdown(signupCountdown - 1), 1000)
    return () => clearTimeout(timer)
  }, [signupCountdown])

  const sendEmailCode = async () => {
    if (loading || !registrationEnabled || !verifyEmail || signupCountdown > 0) return
    if (!signupEmail || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(signupEmail)) {
      setError('请输入正确的邮箱')
      return
    }
    if (signupPassword !== signupPasswordConfirm) {
      setError('两次输入密码不一致')
      return
    }
    if (!captchaId || !captchaAnswer) {
      setError('请完成图形验证码')
      return
    }
    setError('')
    setLoading(true)
    try {
      await authApi.sendEmailVerifyCode(signupEmail, captchaId, captchaAnswer, 'signup')
      setSignupCountdown(60)
      setSignupVerifyCode('')
      setSignupStep(2)
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '发送失败'))
      refresh()
    } finally {
      setLoading(false)
      void fetchCaptcha()
    }
  }

  const handlePasswordLogin = async (e: FormEvent) => {
    e.preventDefault()
    setError('')
    setLoading(true)
    try {
      await loginByPassword(loginEmail, password, captchaId, captchaAnswer)
      navigate('/', { replace: true })
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '登录失败'))
      fetchCaptcha()
    } finally {
      setLoading(false)
    }
  }

  const handleSignup = async (e: FormEvent) => {
    e.preventDefault()
    if (loading || !registrationEnabled) return
    if (verifyEmail && signupStep === 1) {
      if (signupCountdown > 0) {
        setSignupStep(2)
        return
      }
      await sendEmailCode()
      return
    }
    setError('')
    setLoading(true)
    try {
      if (!signupName || signupPassword.length < 6 || signupPassword !== signupPasswordConfirm) {
        throw new Error('请填写完整信息，密码至少 6 位且两次输入一致')
      }
      if (verifyEmail && !/^\d{6}$/.test(signupVerifyCode)) {
        throw new Error('请输入 6 位数字邮箱验证码')
      }
      await signupByEmail({
        email: signupEmail,
        ...(verifyEmail
          ? { verify_code: signupVerifyCode }
          : { captcha_id: captchaId, captcha_answer: captchaAnswer }),
        name: signupName,
        password: signupPassword,
        password_confirm: signupPasswordConfirm,
      })
      navigate('/', { replace: true })
    } catch (err: unknown) {
      setError(getApiErrorMessage(err, '注册失败'))
      refresh()
      if (!verifyEmail) void fetchCaptcha()
    } finally {
      setLoading(false)
    }
  }

  const captchaImg = captchaImage.startsWith('data:') ? captchaImage : `data:image/png;base64,${captchaImage}`

  return (
    <AuthShell
      title={tab === 'password' ? '登录 Floqex' : '注册 Floqex'}
      onBrandClick={() => setTab('password')}
      footer={<SiteFooter variant="auth" />}
    >
      {tab === 'password' || !registrationEnabled ? (
        <LoginForm
          email={loginEmail}
          password={password}
          captchaAnswer={captchaAnswer}
          captchaImage={captchaImage}
          captchaImgSrc={captchaImg}
          loading={loading}
          error={error}
          onEmailChange={setLoginEmail}
          onPasswordChange={setPassword}
          onCaptchaAnswerChange={setCaptchaAnswer}
          onRefreshCaptcha={fetchCaptcha}
          onSubmit={handlePasswordLogin}
          onSwitchToSignup={registrationEnabled ? () => {
            refresh()
            setTab('signup')
            setSignupStep(1)
            setSignupVerifyCode('')
            setError('')
          } : undefined}
        />
      ) : (
        <SignupForm
          verifyEmail={verifyEmail}
          step={signupStep}
          email={signupEmail}
          name={signupName}
          password={signupPassword}
          passwordConfirm={signupPasswordConfirm}
          verifyCode={signupVerifyCode}
          captchaAnswer={captchaAnswer}
          captchaImage={captchaImage}
          captchaImgSrc={captchaImg}
          countdown={signupCountdown}
          loading={loading}
          error={error}
          onEmailChange={(email) => {
            setSignupEmail(email)
            setSignupCountdown(0)
          }}
          onNameChange={setSignupName}
          onPasswordChange={setSignupPassword}
          onPasswordConfirmChange={setSignupPasswordConfirm}
          onVerifyCodeChange={setSignupVerifyCode}
          onCaptchaAnswerChange={setCaptchaAnswer}
          onRefreshCaptcha={fetchCaptcha}
          onResendEmailCode={sendEmailCode}
          onBackToForm={() => {
            setSignupStep(1)
            setError('')
          }}
          onSubmit={handleSignup}
          onSwitchToLogin={() => {
            setTab('password')
            setSignupStep(1)
            setSignupVerifyCode('')
            setError('')
          }}
        />
      )}
    </AuthShell>
  )
}
