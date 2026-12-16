import { useCallback, useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import { workspaceApi, type Provider } from '@/api/workspace'
import {
  getMemoryConfig,
  listMemoryLibraries,
  updateMemoryEmbeddingModel,
  type AppMemoryConfig,
  type MemoryLibrariesPager,
  type MemoryLibrary,
} from '@/api/memory'
import { getApiErrorMessage } from '@/api/client'
import MemoryLibrarySegmentsPanel from '@/components/MemoryLibrarySegmentsPanel'
import Pagination from '@/components/Pagination'
import WorkspaceGroupedModelSelect, {
  type ProviderModelSelection,
} from '@/components/WorkspaceGroupedModelSelect'

type NavId = 'model' | 'libraries'

const NAV_ITEMS: { id: NavId; label: string }[] = [
  { id: 'model', label: '记忆模型配置' },
  { id: 'libraries', label: '记忆库列表' },
]

const SCOPE_LABEL: Record<string, string> = {
  memory: '记忆',
  short_term: '短期（旧）',
  long_term: '长期（旧）',
}

const SOURCE_TYPE_LABEL: Record<string, string> = {
  user: '用户',
  conversation: '会话',
}

function formatScope(s: string | undefined) {
  if (!s) return '—'
  if (s.startsWith('user:')) return '个人记忆'
  return SCOPE_LABEL[s] ?? s
}

function formatSourceType(s: string | undefined) {
  if (!s) return '—'
  return SOURCE_TYPE_LABEL[s] ?? s
}

function formatTime(iso: string | undefined) {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString()
}

export default function MemoryManagement({
  workspaceId,
  appId,
}: {
  workspaceId: string
  appId: string
}) {
  const [open, setOpen] = useState(false)
  const [activeNav, setActiveNav] = useState<NavId>('model')
  const [libraryDetailId, setLibraryDetailId] = useState<string | null>(null)
  const [embedProviders, setEmbedProviders] = useState<Provider[]>([])
  const [embedding, setEmbedding] = useState<ProviderModelSelection | undefined>(undefined)
  const [savedConfig, setSavedConfig] = useState<AppMemoryConfig | null>(null)
  const [modelLoading, setModelLoading] = useState(false)
  const [libraries, setLibraries] = useState<MemoryLibrary[]>([])
  const [librariesPager, setLibrariesPager] = useState<MemoryLibrariesPager | null>(null)
  const [libraryPage, setLibraryPage] = useState(1)
  const [sourceIdDraft, setSourceIdDraft] = useState('')
  const [sourceIdApplied, setSourceIdApplied] = useState('')
  const [librariesLoading, setLibrariesLoading] = useState(false)
  const [librariesErr, setLibrariesErr] = useState('')
  const [saving, setSaving] = useState(false)
  const [loadErr, setLoadErr] = useState('')

  const refreshProviders = useCallback(async () => {
    const res = await workspaceApi.getProviders(workspaceId, { model_type: 'text-embedding' })
    if (Array.isArray(res.data.data)) setEmbedProviders(res.data.data)
  }, [workspaceId])

  const loadModelTabData = useCallback(async () => {
    setModelLoading(true)
    setLoadErr('')
    try {
      await refreshProviders()
      const cfgRes = await getMemoryConfig(workspaceId, appId)
      const cfg = cfgRes.data.data
      setSavedConfig(cfg?.id ? cfg : null)
      if (cfg?.embedding_provider_id && cfg?.embedding_provider_model_id) {
        setEmbedding({
          provider_id: cfg.embedding_provider_id,
          model_id: cfg.embedding_provider_model_id,
          model_name: cfg.embedding_model_name,
        })
      } else {
        setEmbedding(undefined)
      }
    } catch (e) {
      setLoadErr(getApiErrorMessage(e, '加载失败'))
    } finally {
      setModelLoading(false)
    }
  }, [workspaceId, appId, refreshProviders])

  const loadLibrariesTabData = useCallback(async () => {
    setLibrariesLoading(true)
    setLibrariesErr('')
    try {
      const res = await listMemoryLibraries(workspaceId, appId, {
        page: libraryPage,
        source_id: sourceIdApplied || undefined,
      })
      const payload = res.data.data
      setLibraries(Array.isArray(payload?.libraries) ? payload.libraries : [])
      setLibrariesPager(payload?.pager ?? null)
    } catch (e) {
      setLibraries([])
      setLibrariesPager(null)
      setLibrariesErr(getApiErrorMessage(e, '加载失败'))
    } finally {
      setLibrariesLoading(false)
    }
  }, [workspaceId, appId, libraryPage, sourceIdApplied])

  const applySourceIdFilter = useCallback(() => {
    setSourceIdApplied(sourceIdDraft.trim())
    setLibraryPage(1)
  }, [sourceIdDraft])

  const openLibraryDetail = useCallback((libraryRowId: string | undefined) => {
    const id = libraryRowId?.trim()
    if (!id) return
    setLibraryDetailId(id)
  }, [])

  useEffect(() => {
    if (activeNav !== 'libraries') setLibraryDetailId(null)
  }, [activeNav])

  useEffect(() => {
    if (!open) return
    if (activeNav !== 'model') return
    void loadModelTabData()
  }, [open, activeNav, loadModelTabData])

  useEffect(() => {
    if (!open) return
    if (activeNav !== 'libraries') return
    void loadLibrariesTabData()
  }, [open, activeNav, loadLibrariesTabData])

  useEffect(() => {
    if (!open) {
      setSourceIdDraft('')
      setSourceIdApplied('')
      setLibraryPage(1)
      setLibraries([])
      setLibrariesPager(null)
      setLibraryDetailId(null)
    }
  }, [open])

  useEffect(() => {
    if (!open) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape') return
      if (activeNav === 'libraries' && libraryDetailId) {
        e.preventDefault()
        setLibraryDetailId(null)
        return
      }
      setOpen(false)
    }
    document.addEventListener('keydown', onKey)
    return () => document.removeEventListener('keydown', onKey)
  }, [open, activeNav, libraryDetailId])

  const handleSaveEmbedding = async () => {
    const pid = embedding?.provider_id?.trim()
    const mid = embedding?.model_id?.trim()
    if (!pid || !mid) return
    setSaving(true)
    setLoadErr('')
    try {
      const res = await updateMemoryEmbeddingModel(workspaceId, appId, {
        embedding_provider_id: pid,
        embedding_provider_model_id: mid,
      })
      const next = res.data.data
      setSavedConfig(next?.id ? next : null)
      if (next?.embedding_provider_id && next?.embedding_provider_model_id) {
        setEmbedding({
          provider_id: next.embedding_provider_id,
          model_id: next.embedding_provider_model_id,
          model_name: next.embedding_model_name,
        })
      }
    } catch (e) {
      setLoadErr(getApiErrorMessage(e, '保存失败'))
    } finally {
      setSaving(false)
    }
  }

  const modal =
    open &&
    createPortal(
      <div
        className="mem-mgmt-overlay"
        role="presentation"
        onMouseDown={(e) => {
          if (e.target === e.currentTarget) setOpen(false)
        }}
      >
        <div
          className="mem-mgmt-dialog"
          role="dialog"
          aria-modal="true"
          aria-labelledby="mem-mgmt-title"
          onMouseDown={(e) => e.stopPropagation()}
        >
          <div className="mem-mgmt-dialog-head">
            <h2 id="mem-mgmt-title" className="mem-mgmt-dialog-title">
              记忆管理
            </h2>
            <button
              type="button"
              className="mem-mgmt-dialog-close"
              aria-label="关闭"
              onClick={() => setOpen(false)}
            >
              ×
            </button>
          </div>
          <div className="mem-mgmt-dialog-body">
            <nav className="mem-mgmt-nav" aria-label="记忆管理导航">
              {NAV_ITEMS.map((item) => (
                <button
                  key={item.id}
                  type="button"
                  className={`mem-mgmt-nav-item${activeNav === item.id ? ' mem-mgmt-nav-item--active' : ''}`}
                  onClick={() => setActiveNav(item.id)}
                >
                  {item.label}
                </button>
              ))}
            </nav>
            <div className="mem-mgmt-content">
              {activeNav === 'model' && (
                <div className="mem-mgmt-section">
                  <div className="mem-mgmt-section-head">
                    <h3 className="mem-mgmt-section-title">Embedding 模型</h3>
                    <p className="mem-mgmt-section-desc">
                      用户记忆向量写入与检索使用的 text-embedding 模型。
                    </p>
                  </div>
                  {modelLoading ? (
                    <p className="text-muted mem-mgmt-muted">加载中…</p>
                  ) : (
                    <>
                      {loadErr ? <p className="mem-mgmt-error">{loadErr}</p> : null}
                      <div className="form-group">
                        <WorkspaceGroupedModelSelect
                          workspaceId={workspaceId}
                          providers={embedProviders}
                          modelType="text-embedding"
                          label="向量模型"
                          placeholder="请选择 Embedding 模型"
                          value={embedding}
                          onChange={setEmbedding}
                          onProvidersUpdated={setEmbedProviders}
                        />
                      </div>
                      {savedConfig?.id ? (
                        <p className="text-muted mem-mgmt-muted">
                          当前已保存
                          {savedConfig.embedding_model_name
                            ? `：${savedConfig.embedding_model_name}`
                            : ''}
                        </p>
                      ) : (
                        <p className="text-muted mem-mgmt-muted">尚未保存过配置，请选择模型后点击保存。</p>
                      )}
                      <div className="mem-mgmt-actions">
                        <button
                          type="button"
                          className="btn btn-primary"
                          disabled={
                            saving || !embedding?.provider_id?.trim() || !embedding?.model_id?.trim()
                          }
                          onClick={() => void handleSaveEmbedding()}
                        >
                          {saving ? '保存中…' : '保存'}
                        </button>
                      </div>
                    </>
                  )}
                </div>
              )}
              {activeNav === 'libraries' && (
                <div className="mem-mgmt-section">
                  {libraryDetailId ? (
                    <MemoryLibrarySegmentsPanel
                      workspaceId={workspaceId}
                      appId={appId}
                      libraryId={libraryDetailId}
                      onBack={() => setLibraryDetailId(null)}
                    />
                  ) : (
                    <>
                  <div className="mem-mgmt-section-head mem-mgmt-section-head--row">
                    <div>
                      <h3 className="mem-mgmt-section-title">记忆库列表</h3>
                      <p className="mem-mgmt-section-desc">
                        当前应用下已创建的记忆向量库；点击表格行查看分段。
                      </p>
                    </div>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      disabled={librariesLoading}
                      onClick={() => void loadLibrariesTabData()}
                    >
                      {librariesLoading ? '刷新中…' : '刷新'}
                    </button>
                  </div>
                  {librariesLoading ? (
                    <p className="text-muted mem-mgmt-muted">加载中…</p>
                  ) : librariesErr ? (
                    <p className="mem-mgmt-error">{librariesErr}</p>
                  ) : (
                    <>
                      <div className="mem-mgmt-library-query form-group">
                        <label htmlFor="mem-mgmt-library-search">按来源 ID (source_id) 查询</label>
                        <div className="mem-mgmt-inline-field">
                          <input
                            id="mem-mgmt-library-search"
                            type="search"
                            autoComplete="off"
                            placeholder="source_id"
                            value={sourceIdDraft}
                            onChange={(e) => setSourceIdDraft(e.target.value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter') {
                                e.preventDefault()
                                applySourceIdFilter()
                              }
                            }}
                          />
                          <button
                            type="button"
                            className="btn btn-secondary btn-sm"
                            onClick={() => applySourceIdFilter()}
                          >
                            查询
                          </button>
                        </div>
                      </div>
                      {librariesPager && librariesPager.TotalCount === 0 ? (
                        <p className="text-muted mem-mgmt-muted">
                          {sourceIdApplied
                            ? '未找到该来源 ID 的记忆库。'
                            : '暂无记忆库记录。'}
                        </p>
                      ) : (
                        <>
                          <div className="mem-mgmt-table-wrap">
                            <table className="mem-mgmt-table">
                              <thead>
                                <tr>
                                  <th scope="col">作用域</th>
                                  <th scope="col">来源类型</th>
                                  <th scope="col">来源 ID (source_id)</th>
                                  <th scope="col">更新时间</th>
                                </tr>
                              </thead>
                              <tbody>
                                {libraries.map((row) => (
                                  <tr
                                    key={row.id ?? `${row.scope}-${row.source_type}-${row.source_id}`}
                                    className="mem-mgmt-table__lib-row"
                                    tabIndex={0}
                                    role="button"
                                    onClick={() => openLibraryDetail(row.id)}
                                    onKeyDown={(e) => {
                                      if (e.key === 'Enter' || e.key === ' ') {
                                        e.preventDefault()
                                        openLibraryDetail(row.id)
                                      }
                                    }}
                                  >
                                    <td>{formatScope(row.scope)}</td>
                                    <td>{formatSourceType(row.source_type)}</td>
                                    <td className="mem-mgmt-table__mono" title={row.source_id}>
                                      {row.source_id || '—'}
                                    </td>
                                    <td className="mem-mgmt-table__time">{formatTime(row.updated_at)}</td>
                                  </tr>
                                ))}
                              </tbody>
                            </table>
                          </div>
                          {librariesPager ? (
                            <div className="mem-mgmt-library-pager">
                              <Pagination
                                variant="inline"
                                currentPage={librariesPager.CurrentPage}
                                totalPages={librariesPager.TotalPage}
                                totalCount={librariesPager.TotalCount}
                                onPageChange={(p) => setLibraryPage(p)}
                              />
                            </div>
                          ) : null}
                        </>
                      )}
                    </>
                  )}
                </>
              )}
                </div>
              )}
            </div>
          </div>
        </div>
      </div>,
      document.body,
    )

  return (
    <>
      <button
        type="button"
        className="btn btn-secondary btn-sm mem-mgmt-toolbar-btn"
        title="记忆管理"
        onClick={() => setOpen(true)}
      >
        <svg
          className="mem-mgmt-toolbar-icon"
          width="14"
          height="14"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="1.75"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden
        >
          <path d="M4 7h16M4 12h16M4 17h16" />
        </svg>
        记忆管理
      </button>
      {modal}
    </>
  )
}
