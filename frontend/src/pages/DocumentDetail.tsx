import { useEffect, useMemo, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import { datasetApi, type DocumentSegment } from '@/api/dataset'
import ConfirmDialog from '@/components/ConfirmDialog'

function renderRichContent(content: string) {
  const text = content ?? ''
  if (!text) return <span className="hit-rich-text" />
  return <span className="hit-rich-text">{text}</span>
}

function normalizeKeywords(arr: string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of arr) {
    const k = (raw ?? '').trim()
    if (!k || seen.has(k)) continue
    seen.add(k)
    out.push(k)
    if (out.length >= 50) break
  }
  return out
}

function getUnicodeCharCount(text: string): number {
  return Array.from(text ?? '').length
}

export default function DocumentDetail() {
  const { workspaceId, datasetId, documentId } = useParams()
  const { currentId } = useWorkspace()

  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [segments, setSegments] = useState<DocumentSegment[]>([])
  const [page, setPage] = useState(1)
  const [totalPage, setTotalPage] = useState(1)
  const [totalCount, setTotalCount] = useState(0)
  const perPage = 10

  const [confirmDeleteSeg, setConfirmDeleteSeg] = useState<{ id: string; label: string } | null>(null)
  const [deletingSegId, setDeletingSegId] = useState<string | null>(null)

  const [creatingSeg, setCreatingSeg] = useState(false)
  const [createContent, setCreateContent] = useState('')
  const [createKeywords, setCreateKeywords] = useState<string[]>([])
  const [createNewKeyword, setCreateNewKeyword] = useState('')
  const [createAddingKeyword, setCreateAddingKeyword] = useState(false)
  const [creatingLoading, setCreatingLoading] = useState(false)

  const [editingSeg, setEditingSeg] = useState<{ id: string; label: string; content: string } | null>(null)
  const [editingContent, setEditingContent] = useState('')
  const [editingKeywords, setEditingKeywords] = useState<string[]>([])
  const [newKeyword, setNewKeyword] = useState('')
  const [addingKeyword, setAddingKeyword] = useState(false)
  const [savingSegId, setSavingSegId] = useState<string | null>(null)

  const canMutate = useMemo(
    () => !!(workspaceId && datasetId && documentId && currentId === workspaceId),
    [workspaceId, datasetId, documentId, currentId],
  )

  const refreshSegments = async (targetPage = page) => {
    if (!workspaceId || !datasetId || !documentId) return
    try {
      const { data } = await datasetApi.getDocumentSegments(workspaceId, datasetId, documentId, {
        page: targetPage,
        per_page: perPage,
      })
      if (data.status === 0 && data.data) {
        setSegments(data.data.segments ?? [])
        const p = data.data.pager
        if (p) {
          setTotalPage(p.TotalPage ?? 1)
          setTotalCount(p.TotalCount ?? 0)
        } else {
          setTotalPage(1)
          setTotalCount((data.data.segments ?? []).length)
        }
      }
    } catch (e) {
      setError(getApiErrorMessage(e, '加载分段列表失败'))
    }
  }

  useEffect(() => {
    if (currentId !== workspaceId || !workspaceId || !datasetId || !documentId) {
      setLoading(false)
      return
    }
    const load = async () => {
      setLoading(true)
      setError('')
      await refreshSegments(page)
      setLoading(false)
    }
    void load()
  }, [currentId, workspaceId, datasetId, documentId, page])

  useEffect(() => {
    setPage(1)
  }, [workspaceId, datasetId, documentId])

  if (currentId !== workspaceId) return null

  const getSegmentKeywords = (seg: DocumentSegment): string[] => {
    const kw = (seg as any)?.keywords
    if (Array.isArray(kw)) return normalizeKeywords(kw as string[])
    return []
  }

  const requestDeleteSegment = (seg: DocumentSegment, pos: number) => {
    const segId = typeof seg.id === 'string' && seg.id ? seg.id : ''
    if (!segId) return
    setConfirmDeleteSeg({ id: segId, label: `分段 #${pos}` })
  }

  const requestEditSegment = (seg: DocumentSegment, pos: number) => {
    const segId = typeof seg.id === 'string' && seg.id ? seg.id : ''
    if (!segId) return
    const label = `分段 #${pos}`
    const content = typeof seg.content === 'string' ? seg.content : ''
    setEditingSeg({ id: segId, label, content })
    setEditingContent(content)
    setEditingKeywords(getSegmentKeywords(seg))
    setNewKeyword('')
    setAddingKeyword(false)
  }

  const removeKeyword = (k: string) => {
    setEditingKeywords((prev) => prev.filter((x) => x !== k))
  }

  const addKeyword = () => {
    const k = newKeyword.trim()
    if (!k) return
    setEditingKeywords((prev) => normalizeKeywords([...prev, k]))
    setNewKeyword('')
    setAddingKeyword(false)
  }

  const removeCreateKeyword = (k: string) => {
    setCreateKeywords((prev) => prev.filter((x) => x !== k))
  }

  const addCreateKeyword = () => {
    const k = createNewKeyword.trim()
    if (!k) return
    setCreateKeywords((prev) => normalizeKeywords([...prev, k]))
    setCreateNewKeyword('')
    setCreateAddingKeyword(false)
  }

  const confirmEdit = async () => {
    if (!canMutate || !editingSeg?.id) return
    const segId = editingSeg.id
    const nextContent = editingContent
    const nextKeywords = normalizeKeywords(editingKeywords)
    setSavingSegId(segId)
    try {
      const res = await datasetApi.updateDocumentSegment(workspaceId!, datasetId!, documentId!, segId, {
        content: nextContent,
        keywords: nextKeywords,
      })
      if (res.data.status === 0) {
        // 后端可能会更新 tokens 等信息，这里直接刷新当前页
        void refreshSegments(page)
        setEditingSeg(null)
      }
    } catch {
      // Toast 已在拦截器处理
    } finally {
      setSavingSegId(null)
    }
  }

  const openCreateSegment = () => {
    setCreateContent('')
    setCreateKeywords([])
    setCreateNewKeyword('')
    setCreateAddingKeyword(false)
    setCreatingSeg(true)
  }

  const confirmCreate = async () => {
    if (!canMutate || !documentId || !workspaceId || !datasetId) return
    const content = createContent.trim()
    if (!content) return
    const keywords = normalizeKeywords(createKeywords)
    setCreatingLoading(true)
    try {
      const res = await datasetApi.createDocumentSegment(workspaceId, datasetId, documentId, {
        content,
        keywords: keywords.length ? keywords : undefined,
      })
      if (res.data.status === 0) {
        setCreatingSeg(false)
        setCreateContent('')
        setCreateKeywords([])
        // 创建成功后刷新第一页，确保最新分段可见
        if (page === 1) {
          void refreshSegments(1)
        } else {
          setPage(1)
        }
      }
    } catch {
      // Toast 已在拦截器处理
    } finally {
      setCreatingLoading(false)
    }
  }

  const confirmDelete = async () => {
    if (!canMutate || !confirmDeleteSeg?.id) return
    const segId = confirmDeleteSeg.id
    setDeletingSegId(segId)
    try {
      const res = await datasetApi.deleteDocumentSegment(workspaceId!, datasetId!, documentId!, segId)
      if (res.data.status === 0) {
        setSegments((prev) => prev.filter((s) => (s.id ?? '') !== segId))
        setTotalCount((c) => Math.max(0, c - 1))
        setConfirmDeleteSeg(null)
        const nextLen = segments.filter((s) => (s.id ?? '') !== segId).length
        if (nextLen === 0 && page > 1) {
          setPage((p) => Math.max(1, p - 1))
        }
      }
    } catch {
      // Toast 已在拦截器处理
    } finally {
      setDeletingSegId(null)
    }
  }

  return (
    <div className="page">
      <div className="page-header-block">
        <Link to={`/workspaces/${workspaceId}/datasets/${datasetId}`} className="back-link">
          ← 返回文档列表
        </Link>
        <div className="page-header-title-row">
          <h1>文档详情</h1>
        </div>
        <div className="page-header-desc">查看并维护该文档的分段信息。</div>
      </div>

      {loading ? (
        <p>加载中...</p>
      ) : error ? (
        <div className="error-msg">{error}</div>
      ) : (
        <section className="section-block">
          <div className="section-title-row">
            <h2 className="section-title">分段列表</h2>
            <button
              type="button"
              className="btn btn-primary"
              onClick={openCreateSegment}
              disabled={creatingLoading}
            >
              创建分段
            </button>
          </div>

          {segments.length === 0 ? (
            <p className="text-muted">暂无分段</p>
          ) : (
            <div className="kb-step2-preview" style={{ padding: 0 }}>
              <div className="kb-step2-preview-body">
                <ul className="kb-step2-chunk-list">
                  {segments.map((s, idx) => {
                    const text = s.content ?? ''
                    const pos = typeof s.position === 'number' ? s.position : (page - 1) * perPage + idx + 1
                    const segId = typeof s.id === 'string' ? s.id : ''
                    const keywords = getSegmentKeywords(s)
                    const charCount =
                      typeof s.word_count === 'number' && s.word_count >= 0
                        ? s.word_count
                        : getUnicodeCharCount(text)
                    return (
                      <li key={(s.id ?? s.index_node_id ?? `${idx}`) as string} className="kb-step2-chunk-item">
                        <div className="kb-step2-chunk-head">
                          <span className="kb-step2-chunk-title">分段 #{pos}</span>
                          <span className="kb-step2-chunk-meta">
                            {typeof s.tokens === 'number' ? `tokens ${s.tokens} · ` : ''}
                            字符 {charCount}
                          </span>
                          <div className="segment-actions">
                            <button
                              type="button"
                              className="doc-list-item-icon-btn"
                              title={segId ? '编辑分段' : '该分段缺少 id，无法编辑'}
                              disabled={!segId || savingSegId === segId}
                              onClick={() => requestEditSegment(s, pos)}
                              aria-label="编辑分段"
                            >
                              <svg
                                width="16"
                                height="16"
                                viewBox="0 0 24 24"
                                fill="none"
                                stroke="currentColor"
                                strokeWidth="2"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                              >
                                <path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z" />
                                <path d="m15 5 4 4" />
                              </svg>
                            </button>
                            <button
                              type="button"
                              className="doc-list-item-icon-btn doc-list-item-icon-btn--danger"
                              title={segId ? '删除分段' : '该分段缺少 id，无法删除'}
                              disabled={!segId || deletingSegId === segId}
                              onClick={() => requestDeleteSegment(s, pos)}
                              aria-label="删除分段"
                            >
                              <svg
                                width="16"
                                height="16"
                                viewBox="0 0 24 24"
                                fill="none"
                                stroke="currentColor"
                                strokeWidth="2"
                                strokeLinecap="round"
                                strokeLinejoin="round"
                              >
                                <path d="M3 6h18" />
                                <path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6" />
                                <path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2" />
                                <line x1="10" x2="10" y1="11" y2="17" />
                                <line x1="14" x2="14" y1="11" y2="17" />
                              </svg>
                            </button>
                          </div>
                        </div>
                        <div className="kb-step2-chunk-content hit-rich-content">{renderRichContent(text)}</div>
                        <div className="segment-keywords">
                          {keywords.length === 0 ? (
                            <div className="text-muted">暂无关键字</div>
                          ) : (
                            <div className="segment-keywords-chips">
                              {keywords.map((k) => (
                                <span key={k} className="keyword-chip">
                                  {k}
                                </span>
                              ))}
                            </div>
                          )}
                        </div>
                      </li>
                    )
                  })}
                </ul>
              </div>
            </div>
          )}

          {segments.length > 0 && (
            <div className="pagination pagination--in-card">
              <button
                type="button"
                disabled={page <= 1 || totalPage <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                上一页
              </button>

              <div className="pagination-pages" aria-label="分段分页">
                {(() => {
                  const safeTotalPage = Math.max(1, totalPage)
                  const items: Array<number | '...'> = []
                  const start = Math.max(1, page - 2)
                  const end = Math.min(safeTotalPage, page + 2)
                  if (start > 1) {
                    items.push(1)
                    if (start > 2) items.push('...')
                  }
                  for (let p = start; p <= end; p += 1) items.push(p)
                  if (end < safeTotalPage) {
                    if (end < safeTotalPage - 1) items.push('...')
                    items.push(safeTotalPage)
                  }
                  return items.map((it, idx) =>
                    it === '...' ? (
                      <span key={`e-${idx}`} className="pagination-ellipsis">
                        …
                      </span>
                    ) : (
                      <button
                        key={`p-${it}`}
                        type="button"
                        className={`pagination-page-btn ${it === page ? 'active' : ''}`}
                        onClick={() => setPage(it)}
                        disabled={safeTotalPage <= 1}
                        aria-current={it === page ? 'page' : undefined}
                      >
                        {it}
                      </button>
                    ),
                  )
                })()}
              </div>

              <span className="pagination-info">
                第 {page} / {Math.max(1, totalPage)} 页，共 {totalCount} 条
              </span>

              <button
                type="button"
                disabled={page >= totalPage || totalPage <= 1}
                onClick={() => setPage((p) => Math.min(totalPage, p + 1))}
              >
                下一页
              </button>
            </div>
          )}
        </section>
      )}

      <ConfirmDialog
        open={!!confirmDeleteSeg}
        title="确认删除分段？"
        description={confirmDeleteSeg ? `将删除${confirmDeleteSeg.label}，此操作不可恢复。` : ''}
        confirmText="删除"
        cancelText="取消"
        variant="danger"
        loading={!!deletingSegId}
        onCancel={() => !deletingSegId && setConfirmDeleteSeg(null)}
        onConfirm={confirmDelete}
      />

      {editingSeg && (
        <div className="modal-backdrop" onClick={() => !savingSegId && setEditingSeg(null)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <h2>编辑分段</h2>
            <p className="text-muted" style={{ marginBottom: '1rem' }}>
              {editingSeg.label}
            </p>
            <textarea
              className="settings-textarea"
              value={editingContent}
              onChange={(e) => setEditingContent(e.target.value)}
              rows={8}
              placeholder="请输入分段内容"
              disabled={!!savingSegId}
            />
            <div className="form-group" style={{ marginTop: '1rem' }}>
              <label>关键词</label>
              <div className="keyword-editor" aria-label="关键词编辑器">
                {editingKeywords.map((k) => (
                  <span key={k} className="keyword-chip keyword-chip--editable">
                    {k}
                    <button
                      type="button"
                      className="keyword-chip-remove"
                      aria-label={`删除关键词 ${k}`}
                      title="删除"
                      disabled={!!savingSegId}
                      onClick={() => removeKeyword(k)}
                    >
                      ×
                    </button>
                  </span>
                ))}

                {addingKeyword && (
                  <span className="keyword-chip keyword-chip--editable keyword-chip--adding">
                    <input
                      className="keyword-add-input"
                      type="text"
                      value={newKeyword}
                      onChange={(e) => setNewKeyword(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          addKeyword()
                        }
                        if (e.key === 'Escape') {
                          setAddingKeyword(false)
                          setNewKeyword('')
                        }
                      }}
                      onBlur={() => {
                        const k = newKeyword.trim()
                        if (k) {
                          addKeyword()
                        } else {
                          setAddingKeyword(false)
                          setNewKeyword('')
                        }
                      }}
                      placeholder="输入关键词后回车添加"
                      autoFocus
                      disabled={!!savingSegId || editingKeywords.length >= 50}
                      style={{
                        width: `${Math.min(Math.max(newKeyword.trim().length || 2, 2), 20)}ch`,
                      }}
                    />
                  </span>
                )}
                {!savingSegId && editingKeywords.length < 50 && (
                  <button
                    type="button"
                    className="keyword-chip keyword-chip--add"
                    onClick={() => {
                      setAddingKeyword(true)
                      setNewKeyword('')
                    }}
                    disabled={!!savingSegId}
                    aria-label="添加关键词"
                    title="添加关键词"
                  >
                    +
                  </button>
                )}
              </div>
              <div className="text-muted" style={{ marginTop: '0.5rem' }}>
                最多 50 个关键词
              </div>
            </div>
            <div className="modal-actions" style={{ marginTop: '1.25rem' }}>
              <button type="button" className="btn btn-secondary" disabled={!!savingSegId} onClick={() => setEditingSeg(null)}>
                取消
              </button>
              <button
                type="button"
                className="btn btn-primary"
                disabled={!!savingSegId || (!editingContent.trim() && editingKeywords.length === 0)}
                onClick={confirmEdit}
              >
                {savingSegId ? '保存中…' : '保存'}
              </button>
            </div>
            <button type="button" className="modal-close" onClick={() => !savingSegId && setEditingSeg(null)}>
              ×
            </button>
          </div>
        </div>
      )}

      {creatingSeg && (
        <div className="modal-backdrop" onClick={() => !creatingLoading && setCreatingSeg(false)}>
          <div className="modal" onClick={(e) => e.stopPropagation()}>
            <h2>创建分段</h2>
            <p className="text-muted" style={{ marginBottom: '1rem' }}>
              新建一个文档分段，内容将参与后续召回。
            </p>
            <textarea
              className="settings-textarea"
              value={createContent}
              onChange={(e) => setCreateContent(e.target.value)}
              rows={6}
              placeholder="请输入分段内容"
              disabled={creatingLoading}
            />
            <div className="form-group" style={{ marginTop: '1rem' }}>
              <label>关键词</label>
              <div className="keyword-editor" aria-label="关键词编辑器">
                {createKeywords.map((k) => (
                  <span key={k} className="keyword-chip keyword-chip--editable">
                    {k}
                    <button
                      type="button"
                      className="keyword-chip-remove"
                      aria-label={`删除关键词 ${k}`}
                      title="删除"
                      disabled={creatingLoading}
                      onClick={() => removeCreateKeyword(k)}
                    >
                      ×
                    </button>
                  </span>
                ))}

                {createAddingKeyword && (
                  <span className="keyword-chip keyword-chip--editable keyword-chip--adding">
                    <input
                      className="keyword-add-input"
                      type="text"
                      value={createNewKeyword}
                      onChange={(e) => setCreateNewKeyword(e.target.value)}
                      onKeyDown={(e) => {
                        if (e.key === 'Enter') {
                          e.preventDefault()
                          addCreateKeyword()
                        }
                        if (e.key === 'Escape') {
                          setCreateAddingKeyword(false)
                          setCreateNewKeyword('')
                        }
                      }}
                      onBlur={() => {
                        const k = createNewKeyword.trim()
                        if (k) {
                          addCreateKeyword()
                        } else {
                          setCreateAddingKeyword(false)
                          setCreateNewKeyword('')
                        }
                      }}
                      placeholder="输入关键词后回车添加"
                      autoFocus
                      disabled={creatingLoading || createKeywords.length >= 50}
                      style={{
                        width: `${Math.min(Math.max(createNewKeyword.trim().length || 2, 2), 20)}ch`,
                      }}
                    />
                  </span>
                )}
                {!creatingLoading && createKeywords.length < 50 && (
                  <button
                    type="button"
                    className="keyword-chip keyword-chip--add"
                    onClick={() => {
                      setCreateAddingKeyword(true)
                      setCreateNewKeyword('')
                    }}
                    disabled={creatingLoading}
                    aria-label="添加关键词"
                    title="添加关键词"
                  >
                    +
                  </button>
                )}
              </div>
              <div className="text-muted" style={{ marginTop: '0.5rem' }}>
                最多 50 个关键词
              </div>
            </div>
            <div className="modal-actions" style={{ marginTop: '1.25rem' }}>
              <button
                type="button"
                className="btn btn-secondary"
                disabled={creatingLoading}
                onClick={() => setCreatingSeg(false)}
              >
                取消
              </button>
              <button
                type="button"
                className="btn btn-primary"
                disabled={creatingLoading || !createContent.trim()}
                onClick={confirmCreate}
              >
                {creatingLoading ? '创建中…' : '创建'}
              </button>
            </div>
            <button
              type="button"
              className="modal-close"
              onClick={() => !creatingLoading && setCreatingSeg(false)}
            >
              ×
            </button>
          </div>
        </div>
      )}
    </div>
  )
}

