import { Suspense, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Link, Outlet, useLocation, useNavigate } from 'react-router-dom'
import {
  Check, ChevronDown, ChevronsUpDown, Info, Layers, LogOut, Menu, Moon,
  PanelLeft, Plus, Search, Settings, Sun, X,
} from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { useTheme } from '@/contexts/ThemeContext'
import FloqexBrand from '@/components/FloqexBrand'
import SiteFooter from '@/components/SiteFooter'
import { getCurrentPage, pages, themes } from './navigation'
import QuickSearch from './QuickSearch'
import './layout.css'

type MenuName = 'workspace' | 'theme' | 'account'
type Overlay = 'drawer' | 'search' | 'about'

export default function Layout() {
  const { user, logout } = useAuth()
  const { workspaces, currentId, setCurrent } = useWorkspace()
  const { theme, setTheme } = useTheme()
  const { pathname } = useLocation()
  const navigate = useNavigate()
  const [menu, setMenu] = useState<MenuName | null>(null)
  const [overlay, setOverlay] = useState<Overlay | null>(null)
  const [collapsed, setCollapsed] = useState(false)
  const dialogRef = useRef<HTMLDialogElement>(null)
  const mainRef = useRef<HTMLElement>(null)
  const activeLink = useRef<HTMLAnchorElement>(null)
  const workspace = workspaces.find(w => w.id === currentId)
  const active = getCurrentPage(pathname)
  const isCanvas = /\/(?:workflow|harness)\/?$/.test(pathname)
  const isChat = active === '/plaza'
  const fullWidth = isCanvas || isChat
  const currentTitle = pages.find(page => page.to === active)?.title
  const name = user?.name?.trim() || '用户'

  function toggleMenu(target: MenuName) {
    setMenu(current => current === target ? null : target)
  }

  function close() {
    setMenu(null)
    setOverlay(null)
  }

  useLayoutEffect(() => {
    close()
    mainRef.current?.scrollTo(0, 0)
    document.title = currentTitle ? currentTitle + ' · Floqex' : 'Floqex'
    return () => { document.title = 'Floqex' }
  }, [pathname, currentTitle])

  useLayoutEffect(() => {
    const dialog = dialogRef.current
    if (!dialog) return
    dialog.showModal()
    return () => dialog.close()
  }, [overlay])

  useLayoutEffect(() => {
    activeLink.current?.scrollIntoView({ block: 'nearest' })
  }, [active, collapsed, overlay])

  useEffect(() => {
    function dismiss(event: Event) {
      if (event.target instanceof Element && !event.target.closest('.shell-menu')) setMenu(null)
    }
    function shortcuts(event: KeyboardEvent) {
      if (event.key === 'Escape' && menu) {
        event.preventDefault()
        setMenu(null)
      }
      if (!event.defaultPrevented && (event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k' &&
          !document.querySelector('dialog[open], .modal-backdrop, [role="dialog"]')) {
        event.preventDefault()
        setMenu(null)
        setOverlay('search')
      }
    }
    document.addEventListener('pointerdown', dismiss)
    document.addEventListener('focusin', dismiss)
    document.addEventListener('keydown', shortcuts)
    return () => {
      document.removeEventListener('pointerdown', dismiss)
      document.removeEventListener('focusin', dismiss)
      document.removeEventListener('keydown', shortcuts)
    }
  }, [menu])

  const sidebar = (
    <aside className="shell-sidebar">
      <div className="shell-brand">
        <Link to="/dashboard" onClick={close}>
          <FloqexBrand className="floqex-brand" gradientId="floqexBrandSidebar" />
        </Link>
        {overlay === 'drawer' && (
          <button className="shell-icon" onClick={close} aria-label="关闭导航"><X size={19} /></button>
        )}
      </div>
      <div className="shell-menu">
        <button
          className="shell-workspace"
          aria-label="切换工作空间"
          title={workspace?.name || '选择工作空间'}
          aria-expanded={menu === 'workspace'}
          onClick={() => toggleMenu('workspace')}
        >
          <span className="shell-space-icon"><Layers size={17} /></span>
          <span className="shell-ellipsis">{workspace?.name || '选择工作空间'}</span>
          <ChevronsUpDown size={16} />
        </button>
        {menu === 'workspace' && (
          <div className="shell-popup shell-spaces">
            {workspaces.map(w => (
              <button key={w.id} onClick={() => {
                close()
                if (!isChat) setCurrent(w.id)
                else if (w.id !== currentId) setCurrent(w.id, { redirectTo: '/plaza' })
              }} title={w.name}>
                <span className="shell-ellipsis">{w.name}</span>
                {w.id === currentId && <Check size={16} />}
              </button>
            ))}
            <Link to="/workspace" state={{ openJoin: true }} onClick={close}>
              <Plus size={16} />加入工作空间
            </Link>
          </div>
        )}
      </div>
      <nav className="shell-nav" aria-label="主导航">
        {pages.map(({ to, title, icon: Icon, group }) => (
          <div key={to} className={to === '/settings' ? 'shell-settings' : undefined}>
            {group && <div className="shell-group">{group}</div>}
            <Link to={to} ref={active === to ? activeLink : undefined} aria-current={active === to ? 'page' : undefined} onClick={close}>
              <Icon size={19} />{title}
            </Link>
          </div>
        ))}
        <button onClick={() => setOverlay('about')}><Info size={19} />关于 Floqex</button>
      </nav>
    </aside>
  )

  return (
    <div className={`app-shell${fullWidth ? ' app-shell--wide' : ''}`}>
      {!fullWidth && !collapsed && overlay !== 'drawer' && sidebar}
      <div className="shell-body">
        <header className="shell-top">
          {!fullWidth && (
            <button
              className="shell-icon sidebar-toggle"
              aria-label={collapsed ? '展开侧栏' : '收起侧栏'}
              onClick={() => setCollapsed(!collapsed)}
            >
              <PanelLeft size={19} />
            </button>
          )}
          <button className="shell-icon drawer-toggle" aria-label="打开导航" onClick={() => setOverlay('drawer')}>
            <Menu size={20} />
          </button>
          <span className="shell-divider" />
          <span className="shell-page-name">{currentTitle}</span>
          <div className="shell-tools">
            <button className="shell-search" aria-label="搜索页面与操作" onClick={() => setOverlay('search')}>
              <Search size={17} />
              <span>搜索页面与操作</span>
              <kbd>{/Mac|iPhone|iPad/.test(navigator.platform) ? '⌘ K' : 'Ctrl K'}</kbd>
            </button>
            <div className="shell-menu">
              <button className="shell-icon" aria-label="切换主题" aria-expanded={menu === 'theme'} onClick={() => toggleMenu('theme')}>
                <Sun className="shell-sun" size={20} />
                <Moon className="shell-moon" size={19} />
              </button>
              {menu === 'theme' && (
                <div className="shell-popup">
                  {themes.map(({ value, label, Icon }) => (
                    <button key={value} onClick={() => { setTheme(value); close() }}>
                      <Icon size={16} />{label}{theme === value && <Check size={16} />}
                    </button>
                  ))}
                </div>
              )}
            </div>
            <span className="shell-divider" />
            <div className="shell-menu">
              <button className="shell-account" aria-label="用户菜单" aria-expanded={menu === 'account'} onClick={() => toggleMenu('account')}>
                <span className="shell-avatar">{Array.from(name)[0].toUpperCase()}</span>
                <span className="shell-ellipsis">{name}</span><ChevronDown size={15} />
              </button>
              {menu === 'account' && (
                <div className="shell-popup">
                  <div className="shell-user">
                    <strong>{name}</strong>
                    {user?.email && <span>{user.email}</span>}
                  </div>
                  <Link to="/settings" onClick={close}><Settings size={16} />个人设置</Link>
                  <button className="shell-logout" onClick={() => { logout(); navigate('/login') }}>
                    <LogOut size={16} />退出登录
                  </button>
                </div>
              )}
            </div>
          </div>
        </header>
        <main ref={mainRef} className={`main${isCanvas ? ' main--wf-canvas' : isChat ? ' main--plaza-chat' : ''}`}>
          <Suspense fallback={<p className="text-muted" role="status">加载中…</p>}>
            <Outlet />
          </Suspense>
        </main>
      </div>
      {overlay && (
        <dialog
          ref={dialogRef}
          className={`shell-dialog shell-dialog--${overlay}`}
          aria-label={overlay === 'drawer' ? '导航' : overlay === 'about' ? '关于 Floqex' : '搜索页面与操作'}
          onCancel={close}
          onClick={event => { if (event.target === event.currentTarget) close() }}
        >
          {overlay === 'drawer' && sidebar}
          {overlay === 'search' && <QuickSearch hasWorkspace={!!workspace} close={close} />}
          {overlay === 'about' && (
            <div className="shell-about">
              <button className="shell-icon" onClick={close} aria-label="关闭"><X size={19} /></button>
              <FloqexBrand className="floqex-brand" gradientId="floqexBrandAbout" />
              <p>团队 AI 应用协作平台</p>
              <SiteFooter />
            </div>
          )}
        </dialog>
      )}
    </div>
  )
}
