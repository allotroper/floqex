import { useEffect, useState, type FormEvent } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter, NavLink, Navigate, Outlet, Route, Routes, useLocation, useNavigate } from 'react-router-dom'
import { ArrowRight, FolderOpen, KeyRound, LogOut, Plug, Settings2, ShieldCheck, Sparkles, UsersRound } from 'lucide-react'
import { errorText, expiredEvent, request, sessionKey, type Account, type LoginResult } from './api'
import { Brand, LoadState, Message, Password, useNotice } from './ui'
import SettingsPage, { SettingsLayout } from './Settings'
import UsersPage from './Users'
import FilesPage from './Files'
import { CatalogPage } from './WorkspaceCatalog'
import SystemSkills from './SystemSkills'
import McpPage from './SystemMcp'
import FileSettings from './FileSettings'
import './style.css'

function Credentials({ account, accept, message, inSettings = false }: {
  account: Account | null
  accept: (session: LoginResult) => void
  message: string
  inSettings?: boolean
}) {
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const title = !account ? '管理员登录' : account.must_change_password ? '设置新密码' : '修改密码'
  const Icon = account ? KeyRound : ShieldCheck

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy) return
    const form = event.currentTarget
    const fields = Object.fromEntries(new FormData(form))
    if (account) {
      const password = String(fields.new_password)
      if (Array.from(password).length < 8 || new TextEncoder().encode(password).length > 72) {
        return setError('新密码至少 8 个字符，最多 72 字节。')
      }
      if (fields.new_password !== fields.new_password_confirm) return setError('两次输入的新密码不一致。')
      if (fields.new_password === fields.password) return setError('新密码不能与当前密码相同。')
    }
    setBusy(true)
    setError('')
    try {
      const session = await request<LoginResult>(account ? '/auth/password' : '/auth/login', account ? 'PUT' : 'POST', fields)
      form.reset()
      accept(session)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  const form = <form id={inSettings ? 'admin-password-settings' : undefined} tabIndex={inSettings ? -1 : undefined}
    className={inSettings ? 'panel password-settings' : 'panel auth-card'} onSubmit={submit}>
    {inSettings ? <>
      <h2>修改密码</h2>
      <p>保存后，其他设备需要重新登录管理后台。</p>
    </> : <>
      <div className="auth-icon"><Icon size={25} /></div>
      <h1>{title}</h1>
      <p>{account ? '当前为临时密码，请先更改密码再继续。' : '使用独立的后台账号登录。'}</p>
    </>}
    <fieldset disabled={busy}>
      {account ? <input hidden name="username" autoComplete="username" value={account.username} readOnly disabled /> :
        <label className="field">管理员账号
          <input required name="username" autoComplete="username" autoCapitalize="none" spellCheck={false} autoFocus />
        </label>}
      <Password id="password" label={account ? '当前密码' : '密码'} name="password" required
        autoComplete="current-password" placeholder={account ? '请输入当前密码' : '请输入管理员密码'} autoFocus={!!account && !inSettings} />
      {account && <>
        <Password id="new-password" label="新密码" required name="new_password"
          autoComplete="new-password" placeholder="至少 8 个字符，最多 72 字节" />
        <Password id="confirm" label="确认新密码" required name="new_password_confirm"
          autoComplete="new-password" placeholder="再次输入新密码" />
      </>}
      <Message>{error || message}</Message>
      <button type="submit" className={inSettings ? 'primary' : 'primary wide'}>
        {busy ? '处理中…' : account ? '保存新密码' : '登录'}{!inSettings && <ArrowRight size={16} />}
      </button>
    </fieldset>
  </form>

  return inSettings ? form : <main className="auth-page">{form}</main>
}

function AdminUserSettings({ account, saveUsername, acceptPassword }: {
  account: Account
  saveUsername: (username: string) => void
  acceptPassword: (session: LoginResult) => void
}) {
  const [username, setUsername] = useState(account.username)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const next = username.trim()
  const canSave = next !== '' && next !== account.username

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (busy || !canSave) return
    setBusy(true)
    setError('')
    try {
      const updated = await request<Account>('/auth/username', 'PUT', { username: next })
      setUsername(updated.username)
      saveUsername(updated.username)
    } catch (err) {
      setError(errorText(err))
    } finally {
      setBusy(false)
    }
  }

  return <div className="admin-user-settings">
    <form id="admin-username-settings" className="panel account-settings" tabIndex={-1} onSubmit={submit}>
      <h2>账号信息</h2>
      <fieldset disabled={busy}>
        <div className="username-fields">
          <label className="field">后台用户名
            <input required name="username" autoComplete="username" autoCapitalize="none" spellCheck={false}
              value={username} onChange={event => { setUsername(event.target.value); setError('') }} />
          </label>
          <button type="submit" className="primary" disabled={!canSave}>{busy ? '保存中…' : '保存用户名'}</button>
        </div>
        <Message>{error}</Message>
      </fieldset>
    </form>
    <Credentials account={account} accept={acceptPassword} message="" inSettings />
  </div>
}

function AdminLayout() {
  const { pathname, search } = useLocation()
  const catalogQuery = /^\/(skills|mcp)\/?$/i.test(pathname) ? search : ''
  return <div className="admin-layout">
    <aside className="admin-sidebar">
      <nav aria-label="后台导航">
        <section className="sidebar-group" aria-labelledby="sidebar-public-title">
          <h2 id="sidebar-public-title">前台系统</h2>
          <NavLink to="/users" title="用户管理"><UsersRound aria-hidden="true" /><span>用户管理</span></NavLink>
          <NavLink to="/files" title="文件管理"><FolderOpen aria-hidden="true" /><span>文件管理</span></NavLink>
          <NavLink to={'/skills' + catalogQuery} title="技能管理"><Sparkles aria-hidden="true" /><span>技能管理</span></NavLink>
          <NavLink to={'/mcp' + catalogQuery} title="MCP 工具管理"><Plug aria-hidden="true" /><span>MCP 工具管理</span></NavLink>
        </section>
        <section className="sidebar-group" aria-labelledby="sidebar-admin-title">
          <h2 id="sidebar-admin-title">管理后台</h2>
          <NavLink to="/settings" title="设置"><Settings2 aria-hidden="true" /><span>设置</span></NavLink>
        </section>
      </nav>
    </aside>
    <div className="admin-workspace"><Outlet /></div>
  </div>
}

function App() {
  const [account, setAccount] = useState<Account | null>(null)
  const [loading, setLoading] = useState(!!sessionStorage.getItem(sessionKey))
  const [error, setError] = useState('')
  const [notice, setNotice] = useNotice()
  const [loginMessage, setLoginMessage] = useState('')
  const navigate = useNavigate()

  async function refresh() {
    if (!sessionStorage.getItem(sessionKey)) return
    setLoading(true)
    setError('')
    try {
      setAccount(await request<Account>('/auth/me'))
    } catch (err) {
      if (sessionStorage.getItem(sessionKey)) setError(errorText(err))
    } finally {
      setLoading(false)
    }
  }

  useEffect(() => {
    const expired = () => {
      setLoginMessage('登录已失效，请重新登录。')
      setAccount(null)
    }
    window.addEventListener(expiredEvent, expired)
    void refresh()
    return () => window.removeEventListener(expiredEvent, expired)
  }, [])

  function accept({ token, ...next }: LoginResult) {
    sessionStorage.setItem(sessionKey, token)
    setLoginMessage('')
    setAccount(next)
    if (account) setNotice('管理员密码已修改')
    if (account?.initialized && !account.must_change_password && next.initialized && !next.must_change_password) return
    navigate(next.must_change_password ? '/change-password' : next.initialized ? '/settings' : '/setup', { replace: true })
  }

  function saveUsername(username: string) {
    setAccount(current => current && { ...current, username })
    setNotice('后台用户名已保存')
  }

  async function logout() {
    try {
      await request('/auth/logout', 'POST')
      setLoginMessage('')
    } catch {
      setLoginMessage('已退出本地登录，未能确认服务端会话是否注销。')
    } finally {
      sessionStorage.removeItem(sessionKey)
      setAccount(null)
      setNotice('')
      navigate('/login', { replace: true })
    }
  }

  if (loading || error) return <LoadState error={error} retry={refresh} />

  const credentials = <Credentials key={account ? 'change' : 'login'} account={account} accept={accept} message={loginMessage} />
  return <>
    <header>
      <div className="bar">
        <Brand />
        {account && <div className="account">
          <span title={account.username}>{account.username}</span>
          <button className="plain" onClick={logout}><LogOut size={16} />退出</button>
        </div>}
      </div>
    </header>
    {notice}
    <Routes>
      {!account ? <>
        <Route path="/login" element={credentials} />
        <Route path="*" element={<Navigate replace to="/login" />} />
      </> : account.must_change_password ? <>
        <Route path="/change-password" element={credentials} />
        <Route path="*" element={<Navigate replace to="/change-password" />} />
      </> : !account.initialized ? <>
        <Route path="/setup" element={<SettingsPage section="setup" refresh={refresh} />} />
        <Route path="*" element={<Navigate replace to="/setup" />} />
      </> : <>
        <Route element={<AdminLayout />}>
          <Route path="/settings" element={<SettingsLayout />}>
            <Route index element={<SettingsPage key="policy" section="policy" refresh={refresh} />} />
            <Route path="server" element={<SettingsPage key="server" section="server" refresh={refresh} />} />
            <Route path="mail" element={<SettingsPage key="mail" section="mail" refresh={refresh} />} />
            <Route path="files" element={<FileSettings />} />
            <Route path="account" element={<AdminUserSettings account={account} saveUsername={saveUsername} acceptPassword={accept} />} />
            <Route path="password" element={<Navigate replace to="/settings/account" />} />
          </Route>
          <Route path="/users" element={<UsersPage />} />
          <Route path="/files" element={<FilesPage />} />
          <Route path="/skills" element={<CatalogPage kind="skills"><SystemSkills /></CatalogPage>} />
          <Route path="/mcp" element={<McpPage />} />
          <Route path="/change-password" element={<Navigate replace to="/settings/account" />} />
        </Route>
        <Route path="*" element={<Navigate replace to="/settings" />} />
      </>}
    </Routes>
  </>
}

createRoot(document.getElementById('root')!).render(<BrowserRouter><App /></BrowserRouter>)
