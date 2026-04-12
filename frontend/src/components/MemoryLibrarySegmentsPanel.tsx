import { useCallback, useEffect, useState } from 'react'
import { createPortal } from 'react-dom'
import ConfirmDialog from '@/components/ConfirmDialog'
import Select, { type SelectOption } from '@/components/Select'
import {
  createMemoryLibrarySegment,
  deleteMemoryLibrarySegment,
  getMemoryLibrary,
  listMemoryLibrarySegments,
  updateMemoryLibrarySegment,
  type MemoryLibrary,
  type MemorySegment,
  type MemoryLibrariesPager,
} from '@/api/memory'
import { getApiErrorMessage } from '@/api/client'

const SCOPE_LABEL: Record<string, string> = {
  memory: '记忆',
  short_term: '短期（旧）',
  long_term: '长期（旧）',
}

const SOURCE_TYPE_LABEL: Record<string, string> = {
  user: '用户',
  conversation: '会话',
}

/** 与 api/library/deepcore/memory/constants.go SegmentType* 对齐 */
const SEGMENT_TYPE_LABEL: Record<string, string> = {
  short_lean: '内容精简',
  long_fact: '关键事实',
  short_structured: '整合摘要',
}

/** 与 api/library/deepcore/memory/constants.go MemoryType* 对齐 */
const MEMORY_TYPE_LABEL: Record<string, string> = {
  short_term: '短期记忆',
  long_term: '长期记忆',
}

const SEGMENT_TYPE_OPTIONS = ['short_lean', 'long_fact', 'short_structured'] as const
const MEMORY_TYPE_OPTIONS = ['short_term', 'long_term'] as const

const SEGMENT_TYPE_SELECT_OPTIONS: SelectOption[] = SEGMENT_TYPE_OPTIONS.map((v) => ({
  value: v,
  label: SEGMENT_TYPE_LABEL[v],
}))
const MEMORY_TYPE_SELECT_OPTIONS: SelectOption[] = MEMORY_TYPE_OPTIONS.map((v) => ({
  value: v,
  label: MEMORY_TYPE_LABEL[v],
}))

function formatScope(s: string | undefined) {
  if (!s) return '—'
  return SCOPE_LABEL[s] ?? s
}

function formatSourceType(s: string | undefined) {
  if (!s) return '—'
  return SOURCE_TYPE_LABEL[s] ?? s
}

function formatSegmentType(s: string | undefined) {
  if (!s?.trim()) return '—'
  return SEGMENT_TYPE_LABEL[s] ?? s
}

function formatMemoryType(s: string | undefined) {
  if (!s?.trim()) return '—'
  return MEMORY_TYPE_LABEL[s] ?? s
}

function formatTime(iso: string | undefined) {
  if (!iso) return '—'
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return iso
  return d.toLocaleString()
}

function getUnicodeCharCount(text: string): number {
  return Array.from(text ?? '').length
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

function getSegmentKeywords(seg: MemorySegment): string[] {
  const kw = seg.keywords
  if (Array.isArray(kw)) return normalizeKeywords(kw.map((x) => String(x)))
  if (typeof kw === 'string') {
    const t = kw.trim()
    if (!t) return []
    try {
      const j = JSON.parse(t) as unknown
      if (Array.isArray(j)) return normalizeKeywords(j.map((x) => String(x)))
    } catch {
      return []
    }
  }
  return []
}

function renderRichContent(content: string) {
  const text = content ?? ''
  if (!text) return <span className="hit-rich-text" />
  return <span className="hit-rich-text">{text}</span>
}

type Props = {
  workspaceId: string
  appId: string
  libraryId: string
  onBack: () => void
}

export default function MemoryLibrarySegmentsPanel({ workspaceId, appId, libraryId, onBack }: Props) {
  const [libLoading, setLibLoading] = useState(true)
  const [libErr, setLibErr] = useState('')
  const [library, setLibrary] = useState<MemoryLibrary | null>(null)

  const [segLoading, setSegLoading] = useState(true)
  const [segErr, setSegErr] = useState('')
  const [segments, setSegments] = useState<MemorySegment[]>([])
  const [segPager, setSegPager] = useState<MemoryLibrariesPager | null>(null)
  const [segPage, setSegPage] = useState(1)

  const [confirmDeleteSeg, setConfirmDeleteSeg] = useState<{ id: string; label: string } | null>(null)
  const [deletingSegId, setDeletingSegId] = useState<string | null>(null)

  const [editingSeg, setEditingSeg] = useState<{ id: string; label: string; content: string } | null>(null)
  const [editingContent, setEditingContent] = useState('')
  const [editingKeywords, setEditingKeywords] = useState<string[]>([])
  const [newKeyword, setNewKeyword] = useState('')
  const [addingKeyword, setAddingKeyword] = useState(false)
  const [savingSegId, setSavingSegId] = useState<string | null>(null)

  const [creatingSeg, setCreatingSeg] = useState(false)
  const [createContent, setCreateContent] = useState('')
  const [createKeywords, setCreateKeywords] = useState<string[]>([])
  const [createNewKeyword, setCreateNewKeyword] = useState('')
  const [createAddingKeyword, setCreateAddingKeyword] = useState(false)
  const [creatingLoading, setCreatingLoading] = useState(false)
  const [createSegmentType, setCreateSegmentType] = useState<string>(SEGMENT_TYPE_OPTIONS[0])
  const [createMemoryType, setCreateMemoryType] = useState<string>(MEMORY_TYPE_OPTIONS[0])

  const loadLibrary = useCallback(async () => {
    setLibLoading(true)
    setLibErr('')
    try {
      const res = await getMemoryLibrary(workspaceId, appId, libraryId)
      const row = res.data.data
      setLibrary(row?.id ? row : null)
      if (!row?.id) setLibErr('记忆库不存在或无权访问。')
    } catch (e) {
      setLibrary(null)
      setLibErr(getApiErrorMessage(e, '加载记忆库失败'))
    } finally {
      setLibLoading(false)
    }
  }, [workspaceId, appId, libraryId])

  const fetchSegments = useCallback(
    async (page: number) => {
      setSegLoading(true)
      setSegErr('')
      try {
        const res = await listMemoryLibrarySegments(workspaceId, appId, libraryId, { page })
        const payload = res.data.data
        setSegments(Array.isArray(payload?.segments) ? payload.segments : [])
        setSegPager(payload?.pager ?? null)
      } catch (e) {
        setSegments([])
        setSegPager(null)
        setSegErr(getApiErrorMessage(e, '加载分段失败'))
      } finally {
        setSegLoading(false)
      }
    },
    [workspaceId, appId, libraryId],
  )

  useEffect(() => {
    void loadLibrary()
  }, [loadLibrary])

  useEffect(() => {
    setSegPage(1)
  }, [libraryId])

  useEffect(() => {
    void fetchSegments(segPage)
  }, [segPage, fetchSegments])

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

  const requestDeleteSegment = (seg: MemorySegment, pos: number) => {
    const segId = typeof seg.id === 'string' && seg.id ? seg.id : ''
    if (!segId) return
    setConfirmDeleteSeg({ id: segId, label: `分段 #${pos}` })
  }

  const requestEditSegment = (seg: MemorySegment, pos: number) => {
    const segId = typeof seg.id === 'string' && seg.id ? seg.id : ''
    if (!segId) return
    const content = typeof seg.content === 'string' ? seg.content : ''
    setEditingSeg({ id: segId, label: `分段 #${pos}`, content })
    setEditingContent(content)
    setEditingKeywords(getSegmentKeywords(seg))
    setNewKeyword('')
    setAddingKeyword(false)
  }

  const confirmDelete = async () => {
    if (!confirmDeleteSeg?.id) return
    const segId = confirmDeleteSeg.id
    setDeletingSegId(segId)
    try {
      await deleteMemoryLibrarySegment(workspaceId, appId, libraryId, segId)
      setConfirmDeleteSeg(null)
      const nextLen = segments.filter((s) => (s.id ?? '') !== segId).length
      if (nextLen === 0 && segPage > 1) {
        setSegPage((p) => Math.max(1, p - 1))
      } else {
        await fetchSegments(segPage)
      }
    } catch {
      // Toast 由拦截器处理
    } finally {
      setDeletingSegId(null)
    }
  }

  const confirmEdit = async () => {
    if (!editingSeg?.id) return
    const segId = editingSeg.id
    const nextContent = editingContent.trim()
    const nextKeywords = normalizeKeywords(editingKeywords)
    setSavingSegId(segId)
    try {
      await updateMemoryLibrarySegment(workspaceId, appId, libraryId, segId, {
        content: nextContent,
        keywords: nextKeywords,
      })
      await fetchSegments(segPage)
      setEditingSeg(null)
    } catch {
      // Toast
    } finally {
      setSavingSegId(null)
    }
  }

  const openCreateSegment = () => {
    setCreateContent('')
    setCreateKeywords([])
    setCreateNewKeyword('')
    setCreateAddingKeyword(false)
    setCreateSegmentType(SEGMENT_TYPE_OPTIONS[0])
    setCreateMemoryType(MEMORY_TYPE_OPTIONS[0])
    setCreatingSeg(true)
  }

  const confirmCreate = async () => {
    const content = createContent.trim()
    if (!content) return
    const keywords = normalizeKeywords(createKeywords)
    setCreatingLoading(true)
    try {
      await createMemoryLibrarySegment(workspaceId, appId, libraryId, {
        content,
        keywords: keywords.length ? keywords : undefined,
        segment_type: createSegmentType,
        memory_type: createMemoryType,
      })
      setCreatingSeg(false)
      if (segPage === 1) {
        await fetchSegments(1)
      } else {
        setSegPage(1)
      }
    } catch {
      // Toast
    } finally {
      setCreatingLoading(false)
    }
  }

  const totalPage = Math.max(1, segPager?.TotalPage ?? 1)
  const totalCount = segPager?.TotalCount ?? 0

  const subModals =
    typeof document !== 'undefined'
      ? createPortal(
          <>
            <ConfirmDialog
              open={!!confirmDeleteSeg}
              title="确认删除分段？"
              description={confirmDeleteSeg ? `将删除${confirmDeleteSeg.label}，并同步清理向量索引（若存在）。` : ''}
              confirmText="删除"
              cancelText="取消"
              variant="danger"
              loading={!!deletingSegId}
              backdropClassName="mem-mgmt-submodal-backdrop"
              onCancel={() => !deletingSegId && setConfirmDeleteSeg(null)}
              onConfirm={() => void confirmDelete()}
            />

            {editingSeg ? (
              <div
                className="modal-backdrop mem-mgmt-submodal-backdrop"
                onClick={() => !savingSegId && setEditingSeg(null)}
              >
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
                      {addingKeyword ? (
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
                              if (k) addKeyword()
                              else {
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
                      ) : null}
                      {!savingSegId && editingKeywords.length < 50 ? (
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
                      ) : null}
                    </div>
                    <div className="text-muted" style={{ marginTop: '0.5rem' }}>
                      最多 50 个关键词
                    </div>
                  </div>
                  <div className="modal-actions" style={{ marginTop: '1.25rem' }}>
                    <button
                      type="button"
                      className="btn btn-secondary"
                      disabled={!!savingSegId}
                      onClick={() => setEditingSeg(null)}
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      className="btn btn-primary"
                      disabled={
                        !!savingSegId || (!editingContent.trim() && editingKeywords.length === 0)
                      }
                      onClick={() => void confirmEdit()}
                    >
                      {savingSegId ? '保存中…' : '保存'}
                    </button>
                  </div>
                  <button
                    type="button"
                    className="modal-close"
                    onClick={() => !savingSegId && setEditingSeg(null)}
                  >
                    ×
                  </button>
                </div>
              </div>
            ) : null}

            {creatingSeg ? (
              <div
                className="modal-backdrop mem-mgmt-submodal-backdrop"
                onClick={() => !creatingLoading && setCreatingSeg(false)}
              >
                <div className="modal" style={{ width: 480 }} onClick={(e) => e.stopPropagation()}>
                  <h2>创建分段</h2>
                  <p className="text-muted" style={{ marginBottom: '1rem' }}>
                    新建记忆分段，将写入向量库（需已配置 Embedding 模型）。
                  </p>
                  <div className="form-group">
                    <label>分段类型</label>
                    <Select
                      value={createSegmentType}
                      onChange={setCreateSegmentType}
                      options={SEGMENT_TYPE_SELECT_OPTIONS}
                      disabled={creatingLoading}
                    />
                  </div>
                  <div className="form-group">
                    <label>记忆类型</label>
                    <Select
                      value={createMemoryType}
                      onChange={setCreateMemoryType}
                      options={MEMORY_TYPE_SELECT_OPTIONS}
                      disabled={creatingLoading}
                    />
                  </div>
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
                      {createAddingKeyword ? (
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
                              if (k) addCreateKeyword()
                              else {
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
                      ) : null}
                      {!creatingLoading && createKeywords.length < 50 ? (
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
                      ) : null}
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
                      onClick={() => void confirmCreate()}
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
            ) : null}
          </>,
          document.body,
        )
      : null

  return (
    <>
      <div className="mem-mgmt-library-detail">
        <div className="mem-mgmt-section-head mem-mgmt-library-detail-head">
          <button type="button" className="btn btn-link btn-sm mem-mgmt-library-detail-back" onClick={onBack}>
            ← 返回记忆库列表
          </button>
        </div>

        <div className="mem-mgmt-library-detail-meta">
          {libLoading ? (
            <p className="text-muted mem-mgmt-muted">加载记忆库信息…</p>
          ) : libErr ? (
            <p className="mem-mgmt-error">{libErr}</p>
          ) : library ? (
            <p className="mem-mgmt-section-desc">
              作用域：{formatScope(library.scope)} · 来源类型：{formatSourceType(library.source_type)} · 来源 ID：
              <span className="mem-mgmt-table__mono">{library.source_id || '—'}</span>
            </p>
          ) : (
            <p className="text-muted mem-mgmt-muted">—</p>
          )}
        </div>

        <div className="section-title-row mem-mgmt-mem-seg-title-row">
          <h3 className="mem-mgmt-section-title mem-mgmt-library-detail-seg-title">记忆分段</h3>
          <button
            type="button"
            className="btn btn-primary btn-sm"
            onClick={openCreateSegment}
            disabled={creatingLoading || segLoading}
          >
            创建分段
          </button>
        </div>

        {segLoading ? (
          <p className="text-muted mem-mgmt-muted">加载分段…</p>
        ) : segErr ? (
          <p className="mem-mgmt-error">{segErr}</p>
        ) : segPager && segPager.TotalCount === 0 ? (
          <p className="text-muted mem-mgmt-muted">暂无分段。</p>
        ) : (
          <>
            <div className="kb-step2-preview mem-mgmt-mem-seg-preview">
              <div className="kb-step2-preview-body">
                <ul className="kb-step2-chunk-list">
                  {segments.map((s, idx) => {
                    const text = s.content ?? ''
                    const pos =
                      typeof s.position === 'number'
                        ? s.position
                        : (segPage - 1) * (segPager?.PerPage ?? 15) + idx + 1
                    const keywords = getSegmentKeywords(s)
                    const charCount =
                      typeof s.word_count === 'number' && s.word_count >= 0
                        ? s.word_count
                        : getUnicodeCharCount(text)
                    const segId = typeof s.id === 'string' ? s.id : ''
                    return (
                      <li key={(s.id ?? `${pos}-${idx}`) as string} className="kb-step2-chunk-item">
                        <div className="kb-step2-chunk-head mem-seg-chunk-head">
                          <div className="mem-seg-chunk-head-main">
                            <span className="kb-step2-chunk-title">分段 #{pos}</span>
                            <div className="mem-seg-badges" aria-label="分段与记忆类型">
                              <span className="mem-seg-badge mem-seg-badge--segment" title={s.segment_type || undefined}>
                                {formatSegmentType(s.segment_type)}
                              </span>
                              <span className="mem-seg-badge mem-seg-badge--memory" title={s.memory_type || undefined}>
                                {formatMemoryType(s.memory_type)}
                              </span>
                              {s.is_summary ? (
                                <span className="mem-seg-badge mem-seg-badge--flag">摘要</span>
                              ) : null}
                            </div>
                          </div>
                          <span className="kb-step2-chunk-meta mem-seg-chunk-meta">
                            {typeof s.tokens === 'number' ? `tokens ${s.tokens} · ` : ''}
                            字符 {charCount}
                            {formatTime(s.updated_at) !== '—' ? ` · 更新 ${formatTime(s.updated_at)}` : ''}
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

            {segments.length > 0 && segPager ? (
              <div className="pagination pagination--in-card mem-mgmt-mem-seg-pagination">
                <button
                  type="button"
                  disabled={segPage <= 1 || totalPage <= 1}
                  onClick={() => setSegPage((p) => Math.max(1, p - 1))}
                >
                  上一页
                </button>
                <div className="pagination-pages" aria-label="记忆分段分页">
                  {(() => {
                    const safeTotalPage = Math.max(1, totalPage)
                    const page = segPage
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
                    return items.map((it, i) =>
                      it === '...' ? (
                        <span key={`e-${i}`} className="pagination-ellipsis">
                          …
                        </span>
                      ) : (
                        <button
                          key={`p-${it}`}
                          type="button"
                          className={`pagination-page-btn ${it === page ? 'active' : ''}`}
                          onClick={() => setSegPage(it)}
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
                  第 {segPage} / {totalPage} 页，共 {totalCount} 条
                </span>
                <button
                  type="button"
                  disabled={segPage >= totalPage || totalPage <= 1}
                  onClick={() => setSegPage((p) => Math.min(totalPage, p + 1))}
                >
                  下一页
                </button>
              </div>
            ) : null}
          </>
        )}
      </div>
      {subModals}
    </>
  )
}
