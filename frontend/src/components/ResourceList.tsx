import { useEffect, useState, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { ArrowRight, ArrowUpRight, BookOpen, Bot, MessageCircle, Plus, UserRound } from 'lucide-react'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import type { Pager } from '@/api/workspace'
import { formatTimeAgoLabel } from '@/utils/time'
import Pagination from './Pagination'
import '../pages/resources.css'

const catalogs = {
  apps: {
    title: '智能体',
    description: '编排工作流或配置 Harness，调试并发布团队的智能体。',
    empty: '还没有智能体',
    hint: '创建智能体，选择工作流或 Harness。',
    Icon: Bot,
  },
  datasets: {
    title: '知识库',
    description: '集中管理文档，让智能体在回答时引用团队资料。',
    empty: '还没有知识库',
    hint: '上传一份文档，就能创建第一个知识库。',
    Icon: BookOpen,
  },
  plaza: {
    title: '智能体广场',
    description: '选择团队已发布的智能体，开始对话。',
    empty: '还没有已发布的智能体',
    hint: '智能体发布后，团队成员就能在这里与它对话。',
    Icon: MessageCircle,
  },
}

interface Resource {
  id: string
  to: string
  name: string
  detail: string
  icon?: ReactNode
  description?: string
  creator?: string
  date?: string
}

interface ResourcePage {
  items: Resource[]
  pager?: Pager
}

interface ResourceListProps {
  kind: keyof typeof catalogs
  loadPage: (workspaceId: string, page: number) => Promise<ResourcePage>
  onCreate?: () => void
}

export default function ResourceList(props: ResourceListProps) {
  const { currentId, workspaces } = useWorkspace()
  const { title, description, Icon } = catalogs[props.kind]

  return (
    <div className={`page resource-list resource-list--${props.kind}`}>
      <header className="resource-header">
        <h1>{title}</h1>
        {currentId && props.onCreate && (
          <button type="button" className="btn btn-primary" onClick={props.onCreate}>
            <Plus size={17} aria-hidden />创建{title}
          </button>
        )}
        <p>{description}</p>
      </header>
      {currentId ? (
        <ResourceGrid key={currentId} {...props} workspaceId={currentId} />
      ) : (
        <div className="resource-empty">
          <span className="resource-icon"><Icon aria-hidden /></span>
          <h2>请先选择工作空间</h2>
          {workspaces.length ? (
            <Link to="/dashboard">选择工作空间 <ArrowRight size={15} aria-hidden /></Link>
          ) : (
            <Link to="/workspace" state={{ openJoin: true }}>通过邀请码加入 <ArrowRight size={15} aria-hidden /></Link>
          )}
        </div>
      )}
    </div>
  )
}

function ResourceGrid({ workspaceId, kind, loadPage }: ResourceListProps & { workspaceId: string }) {
  const { Icon, empty, hint } = catalogs[kind]
  const [page, setPage] = useState(1)
  const [result, setResult] = useState<ResourcePage | null>(null)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)

  useEffect(() => {
    let cancelled = false
    setError('')
    setResult(null)
    loadPage(workspaceId, page).then(
      (data) => { if (!cancelled) setResult(data) },
      (err) => { if (!cancelled) setError(getApiErrorMessage(err, '加载失败')) },
    )
    return () => { cancelled = true }
  }, [workspaceId, page, loadPage, retry])

  if (error) {
    return (
      <div className="resource-empty">
        <p role="alert">{error}</p>
        <button type="button" className="btn btn-secondary" onClick={() => setRetry((n) => n + 1)}>重新加载</button>
      </div>
    )
  }
  if (!result) return <p className="text-muted" role="status">加载中…</p>
  const { pager, items } = result
  if (!items.length) {
    return (
      <div className="resource-empty">
        <span className="resource-icon"><Icon size={30} strokeWidth={1.7} aria-hidden /></span>
        <h2>{empty}</h2>
        <p>{hint}</p>
        {kind === 'plaza' && (
          <Link to="/apps">前往智能体 <ArrowRight size={15} aria-hidden /></Link>
        )}
        {page > 1 && <button type="button" className="btn btn-secondary" onClick={() => setPage(1)}>返回第一页</button>}
      </div>
    )
  }

  return (
    <>
      <div className="resource-grid">
        {items.map((item) => {
          const time = formatTimeAgoLabel(item.date)
          return (
            <Link key={item.id} className="resource-card" to={item.to}>
              <div className="resource-heading">
                {item.icon ?? <span className="resource-icon"><Icon size={23} strokeWidth={1.8} aria-hidden /></span>}
                <div className="resource-title">
                  <h2 title={item.name}>{item.name}</h2>
                  <span>{item.detail}</span>
                </div>
                <ArrowUpRight className="resource-arrow" size={18} aria-hidden />
              </div>
              {item.description && <p>{item.description}</p>}
              {(item.creator || time) && (
                <div className="resource-meta">
                  {item.creator && (
                    <span className="resource-creator">
                      <UserRound size={13} aria-hidden />
                      <span title={item.creator}>{item.creator}</span>
                    </span>
                  )}
                  {time && (
                    <time dateTime={item.date}>
                      {time}{time === '刚刚' ? '' : '前'}{kind === 'plaza' ? '发布' : '更新'}
                    </time>
                  )}
                </div>
              )}
            </Link>
          )
        })}
      </div>
      {pager && pager.TotalPage > 1 && (
        <Pagination
          variant="inline"
          currentPage={pager.CurrentPage ?? page}
          totalPages={pager.TotalPage}
          totalCount={pager.TotalCount}
          onPageChange={setPage}
        />
      )}
    </>
  )
}
