import { useEffect, useState, type FormEvent, type KeyboardEvent } from 'react'
import { useSearchParams } from 'react-router-dom'
import { FolderOpen, LockKeyhole, Palette, UserRound } from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'
import { useTheme } from '@/contexts/ThemeContext'
import { authApi } from '@/api/auth'
import { showToast } from '@/utils/toast'
import FileSettingsPanel from '@/components/FileSettings'
import CaptchaField from '@/components/auth/CaptchaField'
import { themes } from '@/layouts/navigation'
import './resources.css'
import './settings.css'

const tabs = [
  { key: 'account', title: '账号', Icon: LockKeyhole },
  { key: 'profile', title: '个人信息', Icon: UserRound },
  { key: 'appearance', title: '主题', Icon: Palette },
  { key: 'files', title: '文件管理', Icon: FolderOpen },
] as const

type TabKey = typeof tabs[number]['key']

export default function Settings() {
  const { user, refreshUser, logout } = useAuth()
  const { theme, setTheme } = useTheme()
  const [params, setParams] = useSearchParams()
  const tab = tabs.find(item => item.key === params.get('tab'))?.key ?? 'account'
  function setTab(key: TabKey) {
    setParams(key === 'account' ? {} : { tab: key }, { replace: true })
  }

  function handleTabKey(event: KeyboardEvent<HTMLButtonElement>, index: number) {
    const next = {
      ArrowLeft: (index + tabs.length - 1) % tabs.length,
      ArrowRight: (index + 1) % tabs.length,
      Home: 0,
      End: tabs.length - 1,
    }[event.key]
    if (next === undefined) return
    event.preventDefault()
    setTab(tabs[next].key)
    document.getElementById(`prefs-tab-${tabs[next].key}`)?.focus()
  }

  const [name, setName] = useState(user?.name ?? '')
  const [email, setEmail] = useState(user?.email ?? '')
  const [emailVerifyCode, setEmailVerifyCode] = useState('')
  const [emailCountdown, setEmailCountdown] = useState(0)
  const [captchaId, setCaptchaId] = useState('')
  const [captchaAnswer, setCaptchaAnswer] = useState('')
  const [captchaImage, setCaptchaImage] = useState('')

  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [newPasswordConfirm, setNewPasswordConfirm] = useState('')
  const [saving, setSaving] = useState<'name' | 'email' | 'password' | null>(null)

  const originalEmail = (user?.email ?? '').trim()
  const trimmedEmail = email.trim()
  const isEditingEmail = trimmedEmail.length > 0 && trimmedEmail !== originalEmail

  const captchaImg = captchaImage.startsWith('data:') ? captchaImage : (captchaImage ? `data:image/png;base64,${captchaImage}` : '')

  const fetchCaptcha = async () => {
    try {
      const { data } = await authApi.getCaptcha()
      if (data.status === 0 && data.data) {
        setCaptchaId(data.data.captcha_id)
        setCaptchaImage(data.data.captcha_image)
        setCaptchaAnswer('')
      }
    } catch {
      // toast 由拦截器处理
    }
  }

  useEffect(() => {
    fetchCaptcha()
  }, [])

  useEffect(() => {
    if (isEditingEmail) return
    setEmailVerifyCode('')
    setEmailCountdown(0)
    setCaptchaAnswer('')
  }, [isEditingEmail])

  useEffect(() => {
    if (emailCountdown <= 0) return
    const timer = setTimeout(() => setEmailCountdown(emailCountdown - 1), 1000)
    return () => clearTimeout(timer)
  }, [emailCountdown])

  const sendEmailCode = async (): Promise<boolean> => {
    if (!trimmedEmail || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(trimmedEmail)) {
      showToast('请输入正确的邮箱', 'error')
      return false
    }
    if (!captchaId || !captchaAnswer) {
      showToast('请完成图形验证码', 'error')
      return false
    }
    try {
      await authApi.sendEmailVerifyCode(trimmedEmail, captchaId, captchaAnswer, 'change_email')
      setEmailCountdown(60)
      setEmailVerifyCode('')
      await fetchCaptcha()
      return true
    } catch {
      fetchCaptcha()
      return false
    }
  }

  const onUpdateName = async (e: FormEvent) => {
    e.preventDefault()
    const trimmed = name.trim()
    if (!trimmed) {
      showToast('请输入用户名', 'error')
      return
    }
    setSaving('name')
    try {
      await authApi.updateProfile({ name: trimmed })
      await refreshUser()
      showToast('用户名已更新', 'success')
    } catch {
      // 错误提示由 API 拦截器统一处理，避免重复 toast
    } finally {
      setSaving(null)
    }
  }

  const onUpdateEmail = async (e: FormEvent) => {
    e.preventDefault()
    if (!trimmedEmail || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(trimmedEmail)) {
      showToast('请输入正确的邮箱', 'error')
      return
    }
    if (!isEditingEmail) return
    if (!/^\d{6}$/.test(emailVerifyCode)) {
      showToast('请输入 6 位数字邮箱验证码', 'error')
      return
    }
    setSaving('email')
    try {
      await authApi.updateEmail({ email: trimmedEmail, verify_code: emailVerifyCode })
      await refreshUser()
      showToast('邮箱已更新', 'success')
      setEmailVerifyCode('')
    } catch {
      // 错误提示由 API 拦截器统一处理，避免重复 toast
    } finally {
      setSaving(null)
    }
  }

  const onUpdatePassword = async (e: FormEvent) => {
    e.preventDefault()
    if (!currentPassword || currentPassword.length < 6) {
      showToast('请输入原密码', 'error')
      return
    }
    if (!newPassword || newPassword.length < 6) {
      showToast('新密码至少 6 位', 'error')
      return
    }
    if (newPasswordConfirm !== newPassword) {
      showToast('两次输入密码不一致', 'error')
      return
    }
    setSaving('password')
    try {
      await authApi.updatePassword({ password: currentPassword, new_password: newPassword, new_password_confirm: newPasswordConfirm })
      setCurrentPassword('')
      setNewPassword('')
      setNewPasswordConfirm('')
      logout()
      showToast('密码已更新，请使用新密码重新登录', 'success')
    } catch {
      // 错误提示由 API 拦截器统一处理，避免重复 toast
    } finally {
      setSaving(null)
    }
  }

  return (
    <div className="page resource-list preferences-page">
      <header className="resource-header">
        <h1>个人设置</h1>
      </header>

      <div className="preferences-card">
        <div className="preferences-tabs" role="tablist" aria-label="个人设置">
          {tabs.map(({ key, title, Icon }, index) => (
            <button
              key={key}
              type="button"
              role="tab"
              id={`prefs-tab-${key}`}
              aria-selected={tab === key}
              aria-controls={`prefs-${key}`}
              tabIndex={tab === key ? 0 : -1}
              onClick={() => setTab(key)}
              onKeyDown={(event) => handleTabKey(event, index)}
            >
              <Icon size={16} aria-hidden />{title}
            </button>
          ))}
        </div>

        <section id="prefs-account" role="tabpanel" aria-labelledby="prefs-tab-account" hidden={tab !== 'account'}>
          <form onSubmit={onUpdateEmail} className={isEditingEmail ? '' : 'preferences-email'}>
            <div className="form-group">
              <label htmlFor="settings-email">邮箱</label>
              <input
                id="settings-email"
                inputMode="email"
                autoComplete="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="name@example.com"
              />
            </div>

            {isEditingEmail && (
              <>
                <CaptchaField
                  src={captchaImg}
                  value={captchaAnswer}
                  onChange={setCaptchaAnswer}
                  onRefresh={fetchCaptcha}
                  required={false}
                />
                <div className="form-group verify-code-group">
                  <label htmlFor="prefs-email-code">邮箱验证码</label>
                  <div className="verify-code-row">
                    <input
                      id="prefs-email-code"
                      inputMode="numeric"
                      autoComplete="one-time-code"
                      value={emailVerifyCode}
                      onChange={(e) => setEmailVerifyCode(e.target.value)}
                      placeholder="6 位验证码"
                    />
                    <button
                      type="button"
                      className="send-code-btn"
                      disabled={emailCountdown > 0}
                      onClick={sendEmailCode}
                    >
                      {emailCountdown > 0 ? `${emailCountdown}s 后重发` : '获取验证码'}
                    </button>
                  </div>
                </div>
              </>
            )}

            <button
              type="submit"
              className="btn btn-secondary"
              disabled={
                saving === 'email' ||
                !trimmedEmail ||
                !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(trimmedEmail) ||
                !isEditingEmail ||
                !/^\d{6}$/.test(emailVerifyCode)
              }
            >
              {saving === 'email' ? '提交中…' : '修改邮箱'}
            </button>
          </form>

          <form onSubmit={onUpdatePassword}>
            <div className="form-group">
              <label htmlFor="settings-current-password">当前密码</label>
              <input
                id="settings-current-password"
                type="password"
                autoComplete="current-password"
                value={currentPassword}
                onChange={(e) => setCurrentPassword(e.target.value)}
                placeholder="请输入当前密码"
              />
            </div>
            <div className="form-group">
              <label htmlFor="settings-new-password">新密码</label>
              <input
                id="settings-new-password"
                type="password"
                autoComplete="new-password"
                value={newPassword}
                onChange={(e) => setNewPassword(e.target.value)}
                placeholder="至少 6 位"
              />
            </div>
            <div className="form-group">
              <label htmlFor="settings-new-password-confirm">确认新密码</label>
              <input
                id="settings-new-password-confirm"
                type="password"
                autoComplete="new-password"
                value={newPasswordConfirm}
                onChange={(e) => setNewPasswordConfirm(e.target.value)}
                placeholder="请再次输入新密码"
              />
            </div>
            <div className="preferences-actions">
              <span>修改后需重新登录</span>
              <button
                type="submit"
                className="btn btn-primary"
                disabled={
                  saving === 'password' ||
                  !currentPassword ||
                  currentPassword.length < 6 ||
                  !newPassword ||
                  newPassword.length < 6 ||
                  newPasswordConfirm !== newPassword
                }
              >
                {saving === 'password' ? '提交中…' : '修改密码'}
              </button>
            </div>
          </form>
        </section>

        <section id="prefs-profile" role="tabpanel" aria-labelledby="prefs-tab-profile" hidden={tab !== 'profile'}>
          <form onSubmit={onUpdateName}>
            <div className="form-group">
              <label htmlFor="settings-name">用户名</label>
              <input
                id="settings-name"
                autoComplete="username"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="请输入用户名"
              />
            </div>
            <button type="submit" className="btn btn-primary" disabled={saving === 'name'}>
              {saving === 'name' ? '保存中…' : '保存'}
            </button>
          </form>
        </section>

        <section id="prefs-appearance" role="tabpanel" aria-labelledby="prefs-tab-appearance" hidden={tab !== 'appearance'}>
          <div className="preferences-themes" role="radiogroup" aria-label="主题模式">
            {themes.map(({ value, label, Icon }) => (
              <label key={value}>
                <Icon size={20} aria-hidden />
                {label}
                <input
                  type="radio"
                  name="theme"
                  value={value}
                  checked={theme === value}
                  onChange={() => setTheme(value)}
                />
              </label>
            ))}
          </div>
        </section>

        <section id="prefs-files" role="tabpanel" aria-labelledby="prefs-tab-files" hidden={tab !== 'files'}>
          {tab === 'files' && <FileSettingsPanel />}
        </section>
      </div>
    </div>
  )
}
