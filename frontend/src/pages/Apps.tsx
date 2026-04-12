import { useState, useEffect, useRef, useCallback } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import Pagination from '@/components/Pagination'
import { workspaceApi, type App, type Pager } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'
import { formatTimeAgoLabel } from '@/utils/time'

function EnterIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <path d="M5 12h12" />
      <path d="M13 6l6 6-6 6" />
    </svg>
  )
}

function PlusIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <circle cx="12" cy="12" r="7" />
      <path d="M12 9v6" />
      <path d="M9 12h6" />
    </svg>
  )
}

function WorkflowAgentIcon() {
  return (
    <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <rect x="2" y="4" width="6" height="6" rx="1" />
      <path d="M8 7h4" />
      <rect x="14" y="4" width="6" height="6" rx="1" />
      <path d="M8 17h4" />
      <rect x="2" y="14" width="6" height="6" rx="1" />
      <rect x="14" y="14" width="6" height="6" rx="1" />
    </svg>
  )
}

function HarnessAgentIcon() {
  return (
    <svg width="28" height="28" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <path d="M14.7 6.3a1 1 0 0 0-1.4 0L6 13.6V18h4.4l7.3-7.3a1 1 0 0 0 0-1.4z" />
      <path d="m12 8 4 4" />
      <path d="M3 21h18" />
    </svg>
  )
}

type CreateAgentMode = 'workflow' | 'harness'

const AGENT_TYPE_OPTIONS: { mode: CreateAgentMode; title: string; subtitle: string; icon: () => JSX.Element; disabled?: boolean }[] = [
  { mode: 'workflow', title: '工作流', subtitle: '多步骤编排，适合固定流程，线性执行', icon: WorkflowAgentIcon },
  { mode: 'harness', title: 'Harness（开发中）', subtitle: '自主智能体编排，支持反思修正，状态回溯', icon: HarnessAgentIcon, disabled: true },
]

export default function Apps() {
  const { currentId } = useWorkspace()
  const navigate = useNavigate()
  const [apps, setApps] = useState<App[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [page, setPage] = useState(1)
  const [pager, setPager] = useState<Pager | null>(null)
  const [showCreateModal, setShowCreateModal] = useState(false)
  const [createModalMode, setCreateModalMode] = useState<CreateAgentMode | null>(null)
  const [createModalName, setCreateModalName] = useState('')
  const [creating, setCreating] = useState(false)
  const [createError, setCreateError] = useState('')
  const pageSize = 15
  const lastWorkspaceRef = useRef<string | null>(null)

  const loadApps = useCallback(
    async (nextPage: number) => {
      if (!currentId) return
      setLoading(true)
      setError('')
      try {
        const { data } = await workspaceApi.getApps(currentId, nextPage, pageSize)
        if (data.status === 0 && data.data) {
          const d = data.data as { apps?: App[]; pager?: Pager }
          setApps(d.apps ?? [])
          setPager(d.pager ?? null)
        }
      } catch (err) {
        setError(getApiErrorMessage(err, '加载失败'))
      } finally {
        setLoading(false)
      }
    },
    [currentId, pageSize],
  )

  useEffect(() => {
    if (!currentId) {
      lastWorkspaceRef.current = null
      setLoading(false)
      return
    }
    let cancelled = false
    const go = async () => {
      let loadPage = page
      if (lastWorkspaceRef.current !== currentId) {
        lastWorkspaceRef.current = currentId
        loadPage = 1
        if (page !== 1) setPage(1)
      }
      await loadApps(loadPage)
      if (cancelled) return
    }
    void go()
    return () => {
      cancelled = true
    }
  }, [currentId, page, loadApps])

  const openCreateModal = () => {
    setCreateModalMode('workflow')
    setCreateModalName('')
    setCreateError('')
    setShowCreateModal(true)
  }

  const handleCreateAgent = async () => {
    if (!currentId || creating) return
    if (!createModalMode) {
      setCreateError('请选择智能体类型')
      return
    }
    if (createModalMode !== 'workflow') {
      setCreateError('Harness 模式开发中，暂不可创建')
      return
    }
    const name = createModalName.trim() || '未命名工作流智能体'
    setCreating(true)
    setCreateError('')
    try {
      const { data } = await workspaceApi.createApp(currentId, { name, mode: 'workflow' })
      if (data.status === 0 && data.data) {
        const app = data.data as App
        setShowCreateModal(false)
        await loadApps(1)
        const path = `/workspaces/${currentId}/apps/${app.id}/workflow`
        navigate(path)
      }
    } catch (err) {
      setCreateError(getApiErrorMessage(err, '创建智能体失败'))
    } finally {
      setCreating(false)
    }
  }

  if (!currentId) {
    return (
      <div className="page">
        <h1>智能体</h1>
        <p className="text-muted">请先从左上角选择工作空间</p>
      </div>
    )
  }

  return (
    <div className="page">
      <h1>智能体</h1>
      {loading ? (
        <p>加载中...</p>
      ) : error ? (
        <div className="error-msg">{error}</div>
      ) : (
        <>
          <div className="entry-grid">
            <button
              type="button"
              className="entry-card entry-card--create"
              onClick={openCreateModal}
            >
              <div className="entry-card-body">
                <div className="entry-card-title">创建智能体</div>
              </div>
              <span className="entry-enter-icon" aria-hidden="true">
                <PlusIcon />
              </span>
            </button>
            {apps.map((app) => {
              const isHarness = app.mode === 'harness'
              const TypeIcon = isHarness ? HarnessAgentIcon : WorkflowAgentIcon
              const typeLabel = isHarness ? 'Harness' : '工作流'
              const detailPath = `/workspaces/${currentId}/apps/${app.id}/workflow`
              const timeAgo = formatTimeAgoLabel(app.updated_at ?? app.updatedAt)
              const timePart = timeAgo
                ? `更新于 ${timeAgo}${timeAgo === '刚刚' ? '' : '前'}`
                : ''
              const namePart = (app.creator_name ?? '').trim()
              const nameTimeLine =
                namePart && timePart ? `${namePart} · ${timePart}` : namePart || timePart
              return (
                <Link key={app.id} to={detailPath} className="entry-card">
                  <span className={`entry-type-icon ${isHarness ? 'entry-type-icon--harness' : 'entry-type-icon--workflow'}`} aria-hidden="true">
                    <TypeIcon />
                  </span>
                  <div className="entry-card-body">
                    <div className="entry-card-title">{app.name}</div>
                    <div className="entry-card-meta">
                      <span className={`entry-agent-type-tag ${isHarness ? 'entry-agent-type-tag--harness' : 'entry-agent-type-tag--workflow'}`}>
                        {typeLabel}
                      </span>
                      {nameTimeLine && (
                        <div className="entry-card-subtitle entry-card-subtitle--muted">{nameTimeLine}</div>
                      )}
                    </div>
                  </div>
                  <span className="entry-enter-icon" aria-hidden="true">
                    <EnterIcon />
                  </span>
                </Link>
              )
            })}
          </div>
          {showCreateModal && (
            <div className="modal-backdrop" onClick={() => !creating && setShowCreateModal(false)}>
              <div className="modal modal--type-select" onClick={(e) => e.stopPropagation()}>
                <h2>创建智能体</h2>
                <p className="text-muted">选择要创建的智能体类型</p>
                <div className="agent-type-grid">
                  {AGENT_TYPE_OPTIONS.map((opt) => {
                    const Icon = opt.icon
                    const selected = createModalMode === opt.mode
                    const isDisabled = opt.disabled || creating
                    return (
                      <button
                        key={opt.mode}
                        type="button"
                        className={`agent-type-card ${selected ? 'agent-type-card--selected' : ''} ${opt.disabled ? 'agent-type-card--disabled' : ''}`}
                        disabled={isDisabled}
                        onClick={() => !opt.disabled && setCreateModalMode(opt.mode)}
                      >
                        <span className="agent-type-card__icon">
                          <Icon />
                        </span>
                        <div className="agent-type-card__body">
                          <div className="agent-type-card__title">{opt.title}</div>
                          <div className="agent-type-card__subtitle">{opt.subtitle}</div>
                        </div>
                      </button>
                    )
                  })}
                </div>
                <div className="agent-create-form">
                  <label className="agent-create-form__label" htmlFor="agent-create-name">
                    智能体名称
                  </label>
                  <input
                    id="agent-create-name"
                    type="text"
                    className="agent-create-form__input"
                    placeholder={createModalMode ? (createModalMode === 'workflow' ? '未命名工作流智能体' : 'Harness（开发中）') : '请输入名称'}
                    value={createModalName}
                    onChange={(e) => setCreateModalName(e.target.value)}
                    disabled={creating || createModalMode === 'harness'}
                  />
                </div>
                {createError && <div className="error-msg agent-create-error">{createError}</div>}
                <div className="modal-actions agent-create-actions">
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={creating}
                    onClick={handleCreateAgent}
                  >
                    {creating ? '创建中…' : '创建'}
                  </button>
                </div>
                <button type="button" className="modal-close" onClick={() => !creating && setShowCreateModal(false)}>
                  ×
                </button>
              </div>
            </div>
          )}
          <Pagination
            currentPage={pager?.CurrentPage ?? page}
            totalPages={pager?.TotalPage ?? 1}
            totalCount={pager?.TotalCount}
            onPageChange={setPage}
          />
        </>
      )}
    </div>
  )
}
