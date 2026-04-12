import { useState, useRef, useEffect } from 'react'
import { Outlet, NavLink, useLocation, useNavigate } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import FloqexBrand from '@/components/FloqexBrand'
import { fetchAppMetaAbout } from '@/api/meta'

export default function Layout() {
  const { user, logout } = useAuth()
  const { workspaces, currentId, setCurrent } = useWorkspace()
  const navigate = useNavigate()
  const [modulesExpanded, setModulesExpanded] = useState(false)
  const [workspaceExpanded, setWorkspaceExpanded] = useState(false)
  const [userExpanded, setUserExpanded] = useState(false)
  const [aboutOpen, setAboutOpen] = useState(false)
  const [aboutMeta, setAboutMeta] = useState<{ version: string; github_url: string } | null>(null)
  const [aboutLoading, setAboutLoading] = useState(false)
  const modulesRef = useRef<HTMLDivElement>(null)
  const workspaceRef = useRef<HTMLDivElement>(null)
  const userRef = useRef<HTMLDivElement>(null)
  const location = useLocation()

  const currentWorkspace = workspaces.find((w) => w.id === currentId)
  const isHome = location.pathname === '/' || location.pathname === '/dashboard'
  const isWorkflowCanvas = location.pathname.includes('/workflow')
  const isPlazaChat = /^\/plaza\/apps\/[^/]+\/chat\/?$/.test(location.pathname)

  useEffect(() => {
    const rootEl = document.documentElement
    if (isWorkflowCanvas) {
      rootEl.classList.add('wf-canvas-route')
      document.body.classList.add('wf-canvas-route')
    } else {
      rootEl.classList.remove('wf-canvas-route')
      document.body.classList.remove('wf-canvas-route')
    }
    return () => {
      rootEl.classList.remove('wf-canvas-route')
      document.body.classList.remove('wf-canvas-route')
    }
  }, [isWorkflowCanvas])

  useEffect(() => {
    const rootEl = document.documentElement
    if (isPlazaChat) {
      rootEl.classList.add('plaza-chat-route')
      document.body.classList.add('plaza-chat-route')
    } else {
      rootEl.classList.remove('plaza-chat-route')
      document.body.classList.remove('plaza-chat-route')
    }
    return () => {
      rootEl.classList.remove('plaza-chat-route')
      document.body.classList.remove('plaza-chat-route')
    }
  }, [isPlazaChat])

  useEffect(() => {
    const handleClickOutside = (e: MouseEvent) => {
      const target = e.target as Node
      if (modulesRef.current && !modulesRef.current.contains(target)) setModulesExpanded(false)
      if (workspaceRef.current && !workspaceRef.current.contains(target)) setWorkspaceExpanded(false)
      if (userRef.current && !userRef.current.contains(target)) setUserExpanded(false)
    }
    document.addEventListener('click', handleClickOutside)
    return () => document.removeEventListener('click', handleClickOutside)
  }, [])

  return (
    <div
      className={`layout layout-with-toolbar${isWorkflowCanvas ? ' layout--wf-canvas' : ''}${isPlazaChat ? ' layout--plaza-chat' : ''}`}
    >
      <div className="app-toolbar">
        <div className="app-toolbar-left">
          <div className="toolbar-dropdown-wrap" ref={modulesRef}>
            <button
              type="button"
              className={`toolbar-btn ${modulesExpanded ? 'expanded' : ''}`}
              aria-label="模块"
              title="模块"
              onClick={() => setModulesExpanded((v) => !v)}
            >
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <path d="M3 10.5L12 3l9 7.5" />
                <path d="M5 10v10a1 1 0 0 0 1 1h4v-6h4v6h4a1 1 0 0 0 1-1V10" />
              </svg>
              <span className={`toolbar-chevron ${modulesExpanded ? 'expanded' : ''}`}>▾</span>
            </button>
            {modulesExpanded && (
              <div className="toolbar-dropdown">
                <NavLink to="/dashboard" className={({ isActive }) => (isActive ? 'toolbar-item active' : 'toolbar-item')} onClick={() => setModulesExpanded(false)}>
                  主页
                </NavLink>
                <NavLink to="/plaza" className={({ isActive }) => (isActive ? 'toolbar-item active' : 'toolbar-item')} onClick={() => setModulesExpanded(false)}>
                  广场
                </NavLink>
                <NavLink to="/apps" className={({ isActive }) => (isActive ? 'toolbar-item active' : 'toolbar-item')} onClick={() => setModulesExpanded(false)}>
                  智能体
                </NavLink>
                <NavLink to="/datasets" className={({ isActive }) => (isActive ? 'toolbar-item active' : 'toolbar-item')} onClick={() => setModulesExpanded(false)}>
                  知识库
                </NavLink>
                <NavLink to="/providers" className={({ isActive }) => (isActive ? 'toolbar-item active' : 'toolbar-item')} onClick={() => setModulesExpanded(false)}>
                  模型供应
                </NavLink>
                <NavLink to="/workspace" className={({ isActive }) => (isActive ? 'toolbar-item active' : 'toolbar-item')} onClick={() => setModulesExpanded(false)}>
                  工作空间
                </NavLink>
              </div>
            )}
          </div>

          <div className="toolbar-dropdown-wrap" ref={workspaceRef}>
            <button
              type="button"
              className={`toolbar-btn ${workspaceExpanded ? 'expanded' : ''}`}
              aria-label="工作空间"
              title={currentWorkspace?.name ?? (currentId ? `ID: ${currentId}` : '选择工作空间')}
              onClick={() => setWorkspaceExpanded((v) => !v)}
            >
              <span className="toolbar-btn-text">
                {currentWorkspace?.name ?? (currentId ? `工作空间 ${currentId.slice(-6)}` : '选择工作空间')}
              </span>
              <span className={`toolbar-chevron ${workspaceExpanded ? 'expanded' : ''}`}>▾</span>
            </button>
            {workspaceExpanded && (
              <div className="toolbar-dropdown">
                {workspaces.length === 0 ? (
                  <div className="toolbar-empty">暂无工作空间</div>
                ) : (
                  <ul className="toolbar-list">
                    {workspaces.map((w) => (
                      <li key={w.id}>
                        <button
                          type="button"
                          className={currentId === w.id ? 'active' : ''}
                          onClick={() => {
                            setCurrent(w.id)
                            setWorkspaceExpanded(false)
                          }}
                        >
                          {w.name}
                        </button>
                      </li>
                    ))}
                  </ul>
                )}
              </div>
            )}
          </div>
        </div>

        <div className="app-toolbar-center">
          <FloqexBrand
            gradientId="floqexBrandToolbar"
            className="toolbar-brand"
            markClassName="toolbar-brand-mark"
            wordClassName="toolbar-brand-text"
          />
        </div>

        <div className="app-toolbar-right">
          <div className="toolbar-dropdown-wrap" ref={userRef}>
            <button
              type="button"
              className={`toolbar-btn ${userExpanded ? 'expanded' : ''}`}
              aria-label="用户菜单"
              title="用户菜单"
              onClick={() => setUserExpanded((v) => !v)}
            >
              <span className="toolbar-btn-text">{user?.name || '用户'}</span>
              <span className={`toolbar-chevron ${userExpanded ? 'expanded' : ''}`}>▾</span>
            </button>
            {userExpanded && (
              <div className="toolbar-dropdown toolbar-dropdown-right">
                <button
                  type="button"
                  className="toolbar-action"
                  onClick={() => {
                    setUserExpanded(false)
                    navigate('/settings')
                  }}
                >
                  设置
                </button>
                <button
                  type="button"
                  className="toolbar-action"
                  onClick={() => {
                    setUserExpanded(false)
                    setAboutOpen(true)
                    setAboutLoading(true)
                    setAboutMeta(null)
                    fetchAppMetaAbout()
                      .then(setAboutMeta)
                      .catch(() =>
                        setAboutMeta({
                          version: '0.0.1',
                          github_url: 'https://github.com/allotroper/floqex',
                        })
                      )
                      .finally(() => setAboutLoading(false))
                  }}
                >
                  关于
                </button>
                <button
                  type="button"
                  className="toolbar-action danger"
                  onClick={() => {
                    setUserExpanded(false)
                    logout()
                    navigate('/login')
                  }}
                >
                  登出
                </button>
              </div>
            )}
          </div>
        </div>
      </div>
      {aboutOpen && (
        <div
          className="modal-backdrop"
          role="presentation"
          onClick={() => setAboutOpen(false)}
        >
          <div
            className="modal about-modal"
            role="dialog"
            aria-modal="true"
            aria-labelledby="about-modal-title"
            onClick={(e) => e.stopPropagation()}
          >
            <button type="button" className="modal-close" onClick={() => setAboutOpen(false)} aria-label="关闭">
              ×
            </button>
            <h2 id="about-modal-title">关于</h2>
            <div className="about-modal-body">
              <FloqexBrand
                gradientId="floqexBrandAbout"
                className="about-modal-brand"
                markClassName="about-modal-brand-mark"
                wordClassName="about-modal-brand-name"
              />
              {aboutLoading ? (
                <p className="text-muted about-modal-loading">加载中…</p>
              ) : (
                <>
                  <p className="about-modal-version">版本 {aboutMeta?.version ?? '—'}</p>
                  <a
                    className="about-modal-github"
                    href={aboutMeta?.github_url ?? 'https://github.com/allotroper/floqex'}
                    target="_blank"
                    rel="noopener noreferrer"
                    aria-label="GitHub"
                    title="GitHub"
                  >
                    <svg
                      className="about-modal-github-icon"
                      viewBox="0 0 24 24"
                      width={28}
                      height={28}
                      aria-hidden="true"
                    >
                      <path
                        fill="currentColor"
                        d="M12 .297c-6.63 0-12 5.373-12 12 0 5.303 3.438 9.8 8.205 11.385.6.113.82-.258.82-.577 0-.285-.01-1.04-.015-2.04-3.338.724-4.042-1.61-4.042-1.61C4.422 18.07 3.633 17.7 3.633 17.7c-1.087-.744.084-.729.084-.729 1.205.084 1.838 1.236 1.838 1.236 1.07 1.835 2.809 1.305 3.495.998.108-.776.417-1.305.76-1.605-2.665-.3-5.466-1.332-5.466-5.93 0-1.31.465-2.38 1.235-3.22-.135-.303-.54-1.523.105-3.176 0 0 1.005-.322 3.3 1.23.96-.267 1.98-.399 3-.405 1.02.006 2.04.138 3 .405 2.28-1.552 3.285-1.23 3.285-1.23.645 1.653.24 2.873.12 3.176.765.84 1.23 1.91 1.23 3.22 0 4.61-2.805 5.625-5.475 5.92.42.36.81 1.096.81 2.22 0 1.606-.015 2.896-.015 3.286 0 .315.21.69.825.57C20.565 22.092 24 17.592 24 12.297c0-6.627-5.373-12-12-12"
                      />
                    </svg>
                  </a>
                </>
              )}
            </div>
          </div>
        </div>
      )}
      <div className="layout-content">
        {isHome && (
          <aside className="sidebar">
            <div className="sidebar-header">
              <FloqexBrand
                gradientId="floqexBrandSidebar"
                className="sidebar-brand"
                markClassName="sidebar-logo"
                wordClassName="sidebar-logo-text"
              />
            </div>
            <nav className="sidebar-nav">
              <div className="sidebar-user">
                <div className="sidebar-user-name">{user?.name || '用户'}</div>
                <div className="sidebar-user-email">{user?.email || ''}</div>
              </div>
              <div className="sidebar-sep" aria-hidden="true" />
              <NavLink to="/plaza" className={({ isActive }) => (isActive ? 'nav-item active' : 'nav-item')}>
                广场
              </NavLink>
              <NavLink to="/apps" className={({ isActive }) => (isActive ? 'nav-item active' : 'nav-item')}>
                智能体
              </NavLink>
              <NavLink to="/datasets" className={({ isActive }) => (isActive ? 'nav-item active' : 'nav-item')}>
                知识库
              </NavLink>
              <NavLink to="/providers" className={({ isActive }) => (isActive ? 'nav-item active' : 'nav-item')}>
                模型供应
              </NavLink>
              <NavLink to="/workspace" className={({ isActive }) => (isActive ? 'nav-item active' : 'nav-item')}>
                工作空间
              </NavLink>
            </nav>
          </aside>
        )}
        <main
          className={`main${isWorkflowCanvas ? ' main--wf-canvas' : ''}${isPlazaChat ? ' main--plaza-chat' : ''}`}
        >
          <div className="topbar">
            <div />
          </div>
          <Outlet />
        </main>
      </div>
    </div>
  )
}
