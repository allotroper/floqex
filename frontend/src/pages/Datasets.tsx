import { useState, useEffect, useRef } from 'react'
import { Link, useNavigate } from 'react-router-dom'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import Pagination from '@/components/Pagination'
import { workspaceApi, type Dataset, type Pager } from '@/api/workspace'
import { formatTimeAgoLabel } from '@/utils/time'

function DatasetTypeIcon() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
      <path d="M4 19.5A2.5 2.5 0 0 1 6.5 17H20" />
      <path d="M6.5 2H20v20H6.5A2.5 2.5 0 0 1 4 19.5v-15A2.5 2.5 0 0 1 6.5 2z" />
    </svg>
  )
}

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

/** 与后端 `SimplePageDataset` 默认每页条数一致（服务端分页，不在前端再切片） */
const DATASET_PAGE_SIZE = 10

export default function Datasets() {
  const { currentId } = useWorkspace()
  const [datasets, setDatasets] = useState<Dataset[]>([])
  const [pager, setPager] = useState<Pager | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [page, setPage] = useState(1)
  const navigate = useNavigate()
  const [showCreateModal, setShowCreateModal] = useState(false)
  const lastWorkspaceRef = useRef<string | null>(null)

  useEffect(() => {
    if (!currentId) {
      lastWorkspaceRef.current = null
      setLoading(false)
      return
    }
    let cancelled = false
    const load = async () => {
      let loadPage = page
      if (lastWorkspaceRef.current !== currentId) {
        lastWorkspaceRef.current = currentId
        loadPage = 1
        if (page !== 1) setPage(1)
      }
      setLoading(true)
      setError('')
      try {
        const { data } = await workspaceApi.getDatasets(currentId, loadPage, DATASET_PAGE_SIZE)
        if (cancelled) return
        if (data.status === 0 && data.data) {
          const d = data.data as { datasets?: Dataset[]; pager?: Pager }
          setDatasets(d.datasets ?? [])
          setPager(d.pager ?? null)
        }
      } catch {
        if (!cancelled) setError('加载失败')
      } finally {
        if (!cancelled) setLoading(false)
      }
    }
    void load()
    return () => {
      cancelled = true
    }
  }, [currentId, page])

  if (!currentId) {
    return (
      <div className="page">
        <h1>知识库</h1>
        <p className="text-muted">请先从左上角选择工作空间</p>
      </div>
    )
  }

  const totalPages = Math.max(1, pager?.TotalPage ?? 1)
  const totalCount = typeof pager?.TotalCount === 'number' ? Number(pager.TotalCount) : undefined
  const currentPage = pager?.CurrentPage ?? page

  return (
    <div className="page">
      <h1>知识库</h1>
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
              onClick={() => setShowCreateModal(true)}
            >
              <div className="entry-card-body">
                <div className="entry-card-title">创建知识库</div>
              </div>
              <span className="entry-enter-icon" aria-hidden="true">
                <PlusIcon />
              </span>
            </button>
            {datasets.map((ds) => {
              const timeAgo = formatTimeAgoLabel(ds.updated_at ?? ds.updatedAt)
              const timePart = timeAgo
                ? `更新于 ${timeAgo}${timeAgo === '刚刚' ? '' : '前'}`
                : ''
              const namePart = (ds.creator_name ?? '').trim()
              const nameTimeLine =
                namePart && timePart ? `${namePart} · ${timePart}` : namePart || timePart
              return (
              <Link key={ds.id} to={`/workspaces/${currentId}/datasets/${ds.id}`} className="entry-card">
                <span className="entry-type-icon entry-type-icon--dataset" aria-hidden="true">
                  <DatasetTypeIcon />
                </span>
                <div className="entry-card-body">
                  <div className="entry-card-title">{ds.name}</div>
                  <div className="entry-card-meta">
                    {typeof ds.document_count === 'number' && (
                      <div className="entry-card-subtitle entry-card-subtitle--muted">
                        {ds.document_count} 个文档
                      </div>
                    )}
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
          <Pagination
            currentPage={currentPage}
            totalPages={totalPages}
            totalCount={totalCount}
            onPageChange={setPage}
          />
          {showCreateModal && (
            <div className="modal-backdrop" onClick={() => setShowCreateModal(false)}>
              <div className="modal" onClick={(e) => e.stopPropagation()}>
                <h2>创建知识库</h2>
                <p className="text-muted">请选择创建方式。</p>
                <div className="modal-actions">
                  <button type="button" className="btn btn-secondary" disabled title="暂未开放">
                    创建空知识库（暂未开放）
                  </button>
                  <button
                    type="button"
                    className="btn btn-primary"
                    onClick={() => {
                      setShowCreateModal(false)
                      navigate('/datasets/new')
                    }}
                  >
                    上传文件并创建知识库
                  </button>
                </div>
                <button type="button" className="modal-close" onClick={() => setShowCreateModal(false)}>
                  ×
                </button>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  )
}
