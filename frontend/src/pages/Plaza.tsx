import { Fragment, useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { Link, useNavigate, useParams } from 'react-router-dom'
import {
  BellDot, Bot, Compass, LoaderCircle, PanelLeftClose, Pin, RefreshCw, Search, Workflow, X,
} from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { workspaceApi, type AgentMode, type ReleasedApp } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import { agentModeLabel } from '@/utils/agentModeLabels'
import PlazaChat from './PlazaChat'
import PlazaDialog from './PlazaDialog'
import { filterReleases, plazaMode, readDirectory, sessionActivity, workspaceReleases, type SessionState } from './plazaDirectory'
import './plaza-directory.css'

const activityLabel: Record<SessionState, string> = {
  running: '生成中', approval: '待审批', paused: '已暂停', draft: '草稿', unread: '新回复', attention: '需查看', conversation: '',
}

export default function Plaza() {
  const { currentId, workspaces } = useWorkspace()
  const { user } = useAuth()
  if (!user || !currentId || !workspaces.some(w => w.id === currentId)) {
    return (
      <div className="plaza-chat-state">
        <Compass size={38} aria-hidden />
        <h2>请先选择工作空间</h2>
        {workspaces.length ? <Link to="/dashboard">选择工作空间</Link> :
          <Link to="/workspace" state={{ openJoin: true }}>通过邀请码加入</Link>}
      </div>
    )
  }
  const storageKey = `floqex.plaza:${user.id}:${currentId}`
  return <PlazaWorkspace key={storageKey} workspace={currentId} storageKey={storageKey} userName={user.name?.trim() ?? ''} />
}

function PlazaWorkspace({ workspace, storageKey, userName }: { workspace: string; storageKey: string; userName: string }) {
  const { appId } = useParams()
  const navigate = useNavigate()
  const [preferences] = useState(() => readDirectory(storageKey))
  const [pins, setPins] = useState(preferences.pins)
  const [home, setHome] = useState('')
  const [apps, setApps] = useState<ReleasedApp[]>([])
  const [retry, setRetry] = useState(0)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const [mode, setMode] = useState<AgentMode>()
  const [collapsed, setCollapsed] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [historyTarget, setHistoryTarget] = useState<HTMLDivElement | null>(null)
  const [narrow] = useState(() => window.matchMedia('(max-width: 800px)'))
  const [mobile, setMobile] = useState(narrow.matches)
  const [sessions, setSessions] = useState(new Map<string, SessionState>())
  const current = apps.find(app => app.app_id === (appId ?? home))
  const search = useRef<HTMLInputElement>(null)
  const selected = useRef<HTMLAnchorElement>(null)

  useEffect(() => {
    const resize = () => { setMobile(narrow.matches); setDrawer(false) }
    narrow.addEventListener('change', resize)
    return () => narrow.removeEventListener('change', resize)
  }, [narrow])

  useEffect(() => {
    const controller = new AbortController()
    const { signal } = controller
    setError('')
    setLoading(true)
    workspaceApi.getReleasedApps(workspace, signal).then(({ data }) => {
      if (signal.aborted) return
      const rows = workspaceReleases(data.data?.apps ?? [], workspace)
      const ids = new Set(rows.map(row => row.app_id))
      setSessions(previous => new Map([...previous].filter(([id]) => ids.has(id))))
      setApps(rows)
      setHome(id => rows.find(row => row.app_id === (id || preferences.last))?.app_id ?? rows[0]?.app_id ?? '')
    }).catch(err => {
      if (signal.aborted) return
      if ([401, 403, 404].includes(harnessFailure(err))) {
        setApps([])
        setSessions(new Map())
      }
      setError(getApiErrorMessage(err, '加载智能体失败'))
    }).finally(() => {
      if (!signal.aborted) setLoading(false)
    })
    return () => controller.abort()
  }, [workspace, retry, preferences.last])

  const currentId = current?.app_id
  useEffect(() => { setDrawer(false) }, [appId])
  useEffect(() => {
    if (!currentId) return
    try {
      localStorage.setItem(storageKey, JSON.stringify({ last: currentId, pins: [...pins] }))
    } catch { /* 无痕模式下仍可在当前页面切换、置顶。 */ }
  }, [currentId, pins, storageKey])

  useLayoutEffect(() => {
    if (mobile ? drawer : !collapsed) selected.current?.scrollIntoView({ block: 'nearest' })
  }, [currentId, mobile, drawer, collapsed])

  const report = useCallback((id: string, state: SessionState | undefined, active: boolean) => {
    setSessions(previous => {
      const before = previous.get(id)
      const next = sessionActivity(before, state, active)
      if (next === before) return previous
      const copy = new Map(previous)
      if (next) copy.set(id, next)
      else copy.delete(id)
      return copy
    })
  }, [])

  function togglePin(id: string) {
    setPins(previous => {
      const next = new Set(previous)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  function showDirectory() {
    if (mobile) setDrawer(true)
    else if (collapsed) setCollapsed(false)
    else search.current?.focus()
  }

  const matches = filterReleases(apps, query, mode)
  const pinned = matches.filter(app => pins.has(app.app_id))
  const others = matches.filter(app => !pins.has(app.app_id))
  function finishSelection() {
    setQuery('')
    setDrawer(false)
  }

  function entry(app: ReleasedApp) {
    const id = app.app_id
    const name = app.name?.trim() || '未命名智能体'
    const active = id === currentId
    const type = plazaMode(app)
    const Icon = type === 'harness' ? Bot : Workflow
    const pinned = pins.has(id)
    const state = sessions.get(id)
    const label = state && (!active || state === 'running' || state === 'approval' || state === 'paused') ? activityLabel[state] : ''
    return (
      <Fragment key={id}>
        <div className="plaza-entry" data-selected={active}>
          <Link ref={active ? selected : undefined} to={`/plaza/apps/${id}/chat`} aria-current={active ? 'page' : undefined}
            title={[name, app.description?.trim()].filter(Boolean).join(' · ')}
            onClick={event => {
              if (event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
              if (active) event.preventDefault()
              finishSelection()
            }}>
            <span className="plaza-mark" data-mode={type}><Icon size={20} aria-hidden /></span>
            <span className="plaza-entry-copy">
              <strong>{name}</strong>
              <small>
                {agentModeLabel(type)}
                {label ? <span className="plaza-activity" data-state={state}>
                  {state === 'running' && <LoaderCircle className="plaza-spin" size={12} aria-hidden />}
                  {state === 'approval' && <BellDot size={12} aria-hidden />}{label}
                </span> : app.creator_name && <span> · {app.creator_name}</span>}
              </small>
            </span>
          </Link>
          <button type="button" className="plaza-icon-btn plaza-pin" aria-pressed={pinned}
            aria-label={`${pinned ? '取消置顶' : '置顶'}${name}`} title={pinned ? '取消置顶' : '置顶'} onClick={() => togglePin(id)}>
            <Pin size={15} fill={pinned ? 'currentColor' : 'none'} aria-hidden />
          </button>
        </div>
        {active && <div ref={setHistoryTarget} className="plaza-history-slot" />}
      </Fragment>
    )
  }

  const refresh = () => setRetry(n => n + 1)
  const directory = (
    <aside className="plaza-directory" aria-label="智能体列表">
      <header>
        <h2>智能体<span>{apps.length}</span></h2>
        <button type="button" className="plaza-icon-btn" aria-label="刷新智能体" title="刷新智能体" onClick={refresh} disabled={loading}>
          <RefreshCw className={loading ? 'plaza-spin' : ''} size={16} aria-hidden />
        </button>
        <button type="button" className="plaza-icon-btn" aria-label="收起智能体列表" title="收起智能体列表"
          onClick={() => mobile ? setDrawer(false) : setCollapsed(true)}>
          {mobile ? <X size={18} aria-hidden /> : <PanelLeftClose size={18} aria-hidden />}
        </button>
      </header>
      <div className="plaza-search">
        <Search size={16} aria-hidden />
        <input ref={search} type="search" aria-label="搜索智能体" placeholder="搜索智能体" value={query}
          onChange={event => setQuery(event.target.value)}
          onKeyDown={event => {
            if (event.nativeEvent.isComposing || event.keyCode === 229) return
            if (event.key === 'Escape' && query) { event.preventDefault(); setQuery('') }
            const first = pinned[0] ?? others[0]
            if (event.key === 'Enter' && query.trim() && first) {
              event.preventDefault()
              if (first.app_id !== currentId) navigate(`/plaza/apps/${first.app_id}/chat`)
              finishSelection()
            }
          }} />
        {query && <button className="plaza-icon-btn" type="button" aria-label="清空搜索" onClick={() => {
          setQuery(''); search.current?.focus()
        }}><X size={14} aria-hidden /></button>}
      </div>
      <div role="group" aria-label="筛选智能体类型" className="plaza-tabs">
        {([undefined, 'harness', 'workflow'] as const).map(value =>
          <button type="button" key={value ?? 'all'} aria-pressed={mode === value} onClick={() => setMode(value)}>
            {value ? agentModeLabel(value) : '全部'}
          </button>
        )}
      </div>
      {error && <div className="plaza-chat-error" role="alert">{error}<button type="button" onClick={refresh}>重试</button></div>}
      <div className="plaza-entries">
        {!!pinned.length && <h3>已置顶</h3>}
        {pinned.map(entry)}
        {!!pinned.length && !!others.length && <h3>其他智能体</h3>}
        {others.map(entry)}
        {!matches.length && <div className="plaza-no-match">
          <p>没有匹配的智能体</p>
          <button type="button" onClick={() => { setMode(undefined); setQuery('') }}>清除筛选</button>
        </div>}
      </div>
    </aside>
  )

  if (!apps.length) return (
    <div className="plaza-chat-state">
      {loading ? <p role="status">加载广场…</p> : error ? <p role="alert">{error}</p> : <>
        <Compass size={40} aria-hidden /><h2>还没有已发布的智能体</h2>
        <p>发布后，团队成员就能在广场与它对话。</p>
        <Link to="/apps">前往智能体</Link>
      </>}
      {!loading && <button type="button" className="btn btn-secondary" onClick={refresh}>重新加载</button>}
    </div>
  )

  return (
    <div className="plaza-chat-page">
      {mobile ? drawer && (
        <PlazaDialog className="plaza-directory-drawer" label="切换智能体" onDismiss={() => setDrawer(false)}>
          {directory}
        </PlazaDialog>
      ) : !collapsed && directory}
      {!current && (
        <div className="plaza-chat-state">
          <h2>找不到这个智能体</h2>
          <p>它可能已下架，或不在当前工作空间。</p>
          <button className="btn btn-primary" type="button" onClick={showDirectory}>选择其他智能体</button>
          <Link to="/plaza">进入广场</Link>
        </div>
      )}
      {apps.map(app => {
        const active = app.app_id === currentId
        // 有草稿、历史或进行中任务的会话继续留在当前工作空间内，切换时不打断流式回复。
        if (!active && !sessions.has(app.app_id)) return null
        return <PlazaChat key={app.app_id} app={app} userName={userName} active={active} report={report}
          refresh={refresh} refreshing={loading} refreshVersion={retry} refreshError={error}
          mobile={mobile} collapsed={collapsed} onShowDirectory={showDirectory}
          historyTarget={active ? historyTarget : null} onHideDirectory={() => setDrawer(false)} />
      })}
    </div>
  )
}
