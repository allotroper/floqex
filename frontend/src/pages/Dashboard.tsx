import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import {
  ArrowRight, ArrowUpRight, BookOpen, Bot, CalendarDays, ChevronRight, FolderOpen, Layers,
  UserPlus, Users,
} from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { workspaceApi, type App, type Dataset } from '@/api/workspace'
import { actions } from '@/layouts/navigation'
import { formatTimeAgoLabel } from '@/utils/time'
import './dashboard.css'

const filters = ['全部', '智能体', '知识库'] as const
type ResourceKind = Exclude<typeof filters[number], '全部'>
type Resource = (App | Dataset) & { kind: ResourceKind }

function RecentResources({ workspaceId }: { workspaceId: string }) {
  const [filter, setFilter] = useState<typeof filters[number]>('全部')
  const [resources, setResources] = useState<Resource[] | null>(null)
  const [failed, setFailed] = useState<ResourceKind[]>([])
  const [retry, setRetry] = useState(0)

  useEffect(() => {
    let ignore = false
    setResources(null)
    setFailed([])
    // The two lists are paginated by creation order. Either can be shown if the other fails.
    Promise.allSettled([workspaceApi.getApps(workspaceId), workspaceApi.getDatasets(workspaceId)])
      .then(([apps, datasets]) => {
        if (ignore) return
        const items: Resource[] = []
        const errors: ResourceKind[] = []
        if (apps.status === 'fulfilled') {
          for (const app of apps.value.data.data?.apps ?? []) items.push({ ...app, kind: '智能体' })
        } else errors.push('智能体')
        if (datasets.status === 'fulfilled') {
          for (const dataset of datasets.value.data.data?.datasets ?? []) items.push({ ...dataset, kind: '知识库' })
        } else errors.push('知识库')
        const created = (item: Resource) => Date.parse(item.created_at || '') || 0
        setResources(items.sort((a, b) => created(b) - created(a)))
        setFailed(errors)
      })
    return () => { ignore = true }
  }, [workspaceId, retry])

  const rows = resources?.filter(item => filter === '全部' || item.kind === filter).slice(0, 6)
  const errors = failed.filter(kind => filter === '全部' || kind === filter)

  return (
    <section className="dash-section" aria-labelledby="recent-title">
      <div className="dash-section-head">
        <h2 id="recent-title">最近创建</h2>
        <div role="group" aria-label="资源类型" className="dash-filters">
          {filters.map(type => (
            <button key={type} aria-pressed={filter === type} onClick={() => setFilter(type)}>{type}</button>
          ))}
        </div>
      </div>
      <div className="recent-list">
        {errors.length > 0 && (
          <div className="dash-retry" role="alert">
            {errors.join('、')}加载失败
            <button className="btn btn-secondary" onClick={() => setRetry(v => v + 1)}>重试</button>
          </div>
        )}
        {!rows && <div className="dash-empty" role="status">加载中…</div>}
        {rows?.length === 0 && !errors.length && (
          <div className="dash-empty">
            <FolderOpen size={32} strokeWidth={1.5} />
            <strong>还没有{filter === '全部' ? '智能体或知识库' : filter}</strong>
            <span>使用上方的快捷操作开始创建</span>
          </div>
        )}
        {!!rows?.length && (
          <>
            <div className="recent-row recent-head" aria-hidden="true">
              <span>名称</span><span>类型</span><span>创建者</span><span>创建时间</span>
            </div>
            {rows.map(item => {
              const isApp = item.kind === '智能体'
              const Icon = isApp ? Bot : BookOpen
              const editor = 'mode' in item && item.mode === 'harness' ? 'harness' : 'workflow'
              const path = isApp ? `apps/${item.id}/${editor}` : 'datasets/' + item.id
              const time = formatTimeAgoLabel(item.created_at)
              return (
                <Link className="recent-row" key={item.kind + item.id} to={`/workspaces/${workspaceId}/${path}`}>
                  <span className="recent-name">
                    <span className={`dash-icon tone-${isApp ? 'violet' : 'teal'}`}><Icon size={18} /></span>
                    <span className="shell-ellipsis" title={item.name}>{item.name || '未命名' + item.kind}</span>
                  </span>
                  <span>{item.kind}</span>
                  <span className="shell-ellipsis">{item.creator_name?.trim() || '—'}</span>
                  <time dateTime={item.created_at} title={item.created_at && new Date(item.created_at).toLocaleString()}>
                    {time ? time === '刚刚' ? time : time + '前' : '—'}
                  </time>
                  <ChevronRight size={16} />
                </Link>
              )
            })}
          </>
        )}
      </div>
    </section>
  )
}

function ChooseWorkspace() {
  const { workspaces, setCurrent } = useWorkspace()
  return (
    <section className="dash-section" aria-labelledby="choose-space">
      <div className="dash-section-head">
        <h2 id="choose-space">{workspaces.length ? '选择工作空间' : '加入工作空间'}</h2>
      </div>
      {workspaces.length ? (
        <div className="dash-choices">
          {workspaces.map(w => (
            <button key={w.id} className="dash-action" onClick={() => setCurrent(w.id)}>
              <span className="dash-icon tone-violet"><Layers /></span>
              <strong className="shell-ellipsis" title={w.name}>{w.name}</strong><ArrowRight size={18} />
            </button>
          ))}
        </div>
      ) : (
        <div className="dash-invite">
          <span className="dash-icon tone-violet"><Users /></span>
          <div>
            <strong>使用邀请码加入团队</strong>
            <p>向空间管理员获取邀请码，加入后即可使用团队的智能体和知识库。</p>
          </div>
          <Link className="btn btn-primary" to="/workspace" state={{ openJoin: true }}>输入邀请码</Link>
        </div>
      )}
    </section>
  )
}

export default function Dashboard() {
  const { user } = useAuth()
  const { currentId, workspaces } = useWorkspace()
  const workspace = workspaces.find(w => w.id === currentId)
  const today = new Date()
  const hour = today.getHours()
  const greeting = hour < 6 || hour >= 18 ? '晚上好' : hour < 12 ? '早上好' : hour < 14 ? '中午好' : '下午好'
  const name = user?.name?.trim() || '朋友'

  return (
    <div className="page dashboard">
      <header className="dash-hero">
        <div className="dash-date">
          <CalendarDays size={16} />
          {today.toLocaleDateString('zh-CN', { year: 'numeric', month: 'long', day: 'numeric' })}
          <span>{today.toLocaleDateString('zh-CN', { weekday: 'long' })}</span>
        </div>
        <h1 title={greeting + '，' + name}>{greeting}，{name}</h1>
        {workspace ? (
          <Link className="btn btn-primary" to="/plaza">探索智能体广场 <ArrowRight size={16} /></Link>
        ) : workspaces.length ? (
          <Link className="btn btn-primary" to="/workspace" state={{ openJoin: true }}><UserPlus size={16} />加入其他空间</Link>
        ) : (
          <p>欢迎来到 Floqex</p>
        )}
      </header>

      {workspace ? (
        <>
          <section className="dash-section" aria-labelledby="quick-title">
            <div className="dash-section-head"><h2 id="quick-title">快捷操作</h2></div>
            <div className="dash-actions">
              {actions.map(({ title, icon: Icon, to, state, tone, description }) => (
                <Link key={to} className="dash-action" to={to} state={state}>
                  <span className={`dash-icon tone-${tone}`}><Icon size={24} strokeWidth={1.85} /></span>
                  <div><strong>{title}</strong><span>{description}</span></div>
                  <ArrowUpRight size={17} />
                </Link>
              ))}
            </div>
          </section>
          <RecentResources key={workspace.id} workspaceId={workspace.id} />
        </>
      ) : <ChooseWorkspace />}
    </div>
  )
}
