import { useEffect, useMemo, useState, type FormEvent } from 'react'
import { useAuth } from '@/contexts/AuthContext'
import { useTheme, type ThemeMode } from '@/contexts/ThemeContext'
import { authApi } from '@/api/auth'
import { showToast } from '@/utils/toast'
import Select, { type SelectOption } from '@/components/Select'

const THEME_OPTIONS: SelectOption[] = [
  { value: 'system', label: '跟随系统' },
  { value: 'light', label: '明亮' },
  { value: 'dark', label: '黑暗' },
]

type TabKey = 'profile' | 'account' | 'appearance'

export default function Settings() {
  const { user, refreshUser, logout } = useAuth()
  const { theme, setTheme } = useTheme()
  const [tab, setTab] = useState<TabKey>('account')

  const tabTitle = useMemo(() => {
    if (tab === 'profile') return '个人信息'
    if (tab === 'account') return '账号'
    return '主题'
  }, [tab])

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
    <div className="settings-layout">
      <aside className="settings-sidebar">
        <div className="settings-sidebar-header">
          <div className="settings-user-name">{user?.name || '用户'}</div>
          <div className="settings-user-email">{user?.email || ''}</div>
        </div>

        <nav className="settings-nav">
          <button type="button" className={tab === 'profile' ? 'settings-nav-item active' : 'settings-nav-item'} onClick={() => setTab('profile')}>
            个人信息
          </button>
          <button type="button" className={tab === 'account' ? 'settings-nav-item active' : 'settings-nav-item'} onClick={() => setTab('account')}>
            账号
          </button>
          <button type="button" className={tab === 'appearance' ? 'settings-nav-item active' : 'settings-nav-item'} onClick={() => setTab('appearance')}>
            主题
          </button>
        </nav>
      </aside>

      <section className="settings-content">
        <div className="settings-title">
          <h2>{tabTitle}</h2>
        </div>

        {tab === 'profile' && (
          <div className="settings-card">
            <div className="settings-section-head">
              <div className="settings-section-title">个人信息</div>
              <div className="settings-section-sub">修改用户名。</div>
            </div>

            <form onSubmit={onUpdateName}>
              <div className="form-group">
                <label htmlFor="settings-name">用户名</label>
                <input id="settings-name" value={name} onChange={(e) => setName(e.target.value)} placeholder="请输入用户名" />
              </div>
              <div className="settings-actions">
                <button type="submit" className="btn btn-primary" disabled={saving === 'name'}>
                  {saving === 'name' ? '保存中...' : '保存'}
                </button>
              </div>
            </form>
          </div>
        )}

        {tab === 'account' && (
          <div className="settings-card">
            <div className="settings-section">
              <div className="settings-section-head">
                <div className="settings-section-title">账号</div>
                <div className="settings-section-sub">修改邮箱、修改密码。</div>
              </div>

              <form onSubmit={onUpdateEmail}>
                <div className="form-group">
                  <label htmlFor="settings-email">邮箱</label>
                  <input id="settings-email" value={email} onChange={(e) => setEmail(e.target.value)} placeholder="name@example.com" />
                </div>

                {isEditingEmail && (
                  <>
                    <div className="form-group">
                      <label>图形验证码</label>
                      <div className="settings-captcha-row">
                        <input value={captchaAnswer} onChange={(e) => setCaptchaAnswer(e.target.value)} placeholder="请输入 6 位验证码" />
                        <button type="button" className="send-code-btn" onClick={fetchCaptcha}>
                          {captchaImg ? <img src={captchaImg} alt="captcha" className="settings-captcha-img" /> : '刷新'}
                        </button>
                      </div>
                    </div>

                    <div className="form-group verify-code-group">
                      <label>邮箱验证码</label>
                      <div className="verify-code-row">
                        <input
                          value={emailVerifyCode}
                          onChange={(e) => setEmailVerifyCode(e.target.value)}
                          placeholder="请输入 6 位邮箱验证码"
                        />
                        <button
                          type="button"
                          className="send-code-btn"
                          disabled={emailCountdown > 0}
                          onClick={sendEmailCode}
                        >
                          {emailCountdown > 0 ? `重新发送(${emailCountdown}s)` : '获取验证码'}
                        </button>
                      </div>
                    </div>
                  </>
                )}

                <div className="settings-actions">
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
                    {saving === 'email' ? '提交中...' : '修改邮箱'}
                  </button>
                </div>
              </form>
            </div>

            <div className="settings-divider" />

            <div className="settings-section">
              <form onSubmit={onUpdatePassword} className="settings-grid">
                <div className="form-group">
                  <label htmlFor="settings-current-password">当前密码</label>
                  <input id="settings-current-password" type="password" value={currentPassword} onChange={(e) => setCurrentPassword(e.target.value)} placeholder="请输入当前密码" />
                </div>
                <div className="form-group">
                  <label htmlFor="settings-new-password">新密码</label>
                  <input id="settings-new-password" type="password" value={newPassword} onChange={(e) => setNewPassword(e.target.value)} placeholder="请输入新密码" />
                </div>
                <div className="form-group">
                  <label htmlFor="settings-new-password-confirm">确认新密码</label>
                  <input
                    id="settings-new-password-confirm"
                    type="password"
                    value={newPasswordConfirm}
                    onChange={(e) => setNewPasswordConfirm(e.target.value)}
                    placeholder="请再次输入新密码"
                  />
                </div>
                <div className="settings-actions">
                  <button
                    type="submit"
                    className="btn btn-secondary"
                    disabled={
                      saving === 'password' ||
                      !currentPassword ||
                      currentPassword.length < 6 ||
                      !newPassword ||
                      newPassword.length < 6 ||
                      newPasswordConfirm !== newPassword
                    }
                  >
                    {saving === 'password' ? '提交中...' : '修改密码'}
                  </button>
                </div>
              </form>
            </div>
          </div>
        )}

        {tab === 'appearance' && (
          <div className="settings-card">
            <div className="settings-section-head">
              <div className="settings-section-title">主题</div>
              <div className="settings-section-sub">选择系统、明亮或黑暗主题。</div>
            </div>

            <div className="form-group">
              <label>主题模式</label>
              <Select value={theme} options={THEME_OPTIONS} onChange={(v) => setTheme(v as ThemeMode)} />
            </div>
          </div>
        )}
      </section>
    </div>
  )
}

