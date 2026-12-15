import { useState, type FormEvent } from 'react'
import { authApi } from '@/api/auth'
import { getApiErrorMessage } from '@/api/client'
import { useAuth } from '@/contexts/AuthContext'
import { showToast } from '@/utils/toast'
import AuthShell from './AuthShell'

export default function ChangePassword() {
  const { logout } = useAuth()
  const [loading, setLoading] = useState(false)
  const [error, setError] = useState('')

  const submit = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault()
    const fields = new FormData(event.currentTarget)
    const password = String(fields.get('password'))
    const newPassword = String(fields.get('new_password'))
    const confirm = String(fields.get('confirm'))
    if (newPassword !== confirm) return setError('两次输入的新密码不一致')
    if (password === newPassword) return setError('新密码不能与当前密码相同')
    if (new TextEncoder().encode(newPassword).length > 72) return setError('新密码不能超过 72 字节')
    setError('')
    setLoading(true)
    try {
      await authApi.updatePassword({ password, new_password: newPassword, new_password_confirm: confirm })
      logout()
      showToast('密码已更新，请使用新密码重新登录', 'success')
    } catch (err) {
      setError(getApiErrorMessage(err, '修改密码失败，请重试'))
    } finally {
      setLoading(false)
    }
  }

  return (
    <AuthShell title="设置新密码" onBrandClick={logout}>
      <p className="auth-explanation">管理员要求你先更换密码，再进入工作空间。</p>
      <form onSubmit={submit}>
        <div className="form-group">
          <label htmlFor="current-password">当前密码</label>
          <input id="current-password" name="password" autoComplete="current-password" type="password" required />
        </div>
        <div className="form-group">
          <label htmlFor="new-password">新密码</label>
          <input id="new-password" name="new_password" autoComplete="new-password" type="password" placeholder="至少 6 个字符" required minLength={6} />
        </div>
        <div className="form-group">
          <label htmlFor="confirm-password">确认新密码</label>
          <input id="confirm-password" name="confirm" autoComplete="new-password" type="password" required minLength={6} />
        </div>
        {error && <div role="alert" className="error-msg">{error}</div>}
        <button type="submit" className="submit-btn" disabled={loading}>{loading ? '保存中…' : '保存并重新登录'}</button>
      </form>
      <div className="auth-switch">
        <button type="button" className="auth-switch-link" disabled={loading} onClick={logout}>退出登录</button>
      </div>
    </AuthShell>
  )
}
