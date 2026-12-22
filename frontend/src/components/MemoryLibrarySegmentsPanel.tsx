import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { ArrowLeft, Check, ChevronRight, Copy, Pencil, Plus, Trash2, X } from 'lucide-react'
import {
  createMemoryLibrarySegment,
  deleteMemoryLibrarySegment,
  getMemoryLibrary,
  listMemoryLibrarySegments,
  updateMemoryLibrarySegment,
  type MemoryLibrary,
  type MemorySegment,
  type MemorySegmentsListData,
} from '@/api/memory'
import { getApiErrorMessage } from '@/api/client'
import Select from '@/components/Select'
import MemoryDialog, { MemoryFeedback } from './MemoryDialog'
import { MemoryScope, MemorySource, MemoryTime } from './MemoryLibraryFields'

// 与 api/library/deepcore/memory/constants.go 对齐
const SEGMENT_TYPES: Record<string, string> = {
  short_lean: '内容精简',
  long_fact: '关键事实',
  short_structured: '整合摘要',
}

const MEMORY_TYPES: Record<string, string> = {
  short_term: '短期记忆',
  long_term: '长期记忆',
}

function getSegmentKeywords(segment: MemorySegment): string[] {
  let keywords = segment.keywords
  if (typeof keywords === 'string') {
    try {
      keywords = JSON.parse(keywords)
    } catch {
      return []
    }
  }
  if (!Array.isArray(keywords)) return []
  return [...new Set(keywords.map((item) => String(item ?? '').trim()).filter(Boolean))].slice(0, 50)
}

type LibraryProps = { workspaceId: string; appId: string; libraryId: string }

type SegmentAction =
  | { kind: 'create' }
  | { kind: 'edit' | 'delete'; id: string; position: number; segment: MemorySegment }

export default function MemoryLibrarySegmentsPanel({
  workspaceId, appId, libraryId, onBack,
}: LibraryProps & { onBack: () => void }) {
  const backRef = useRef<HTMLButtonElement>(null)
  const [library, setLibrary] = useState<MemoryLibrary | null>(null)
  const [libraryError, setLibraryError] = useState('')
  const [attempt, setAttempt] = useState(0)
  const [request, setRequest] = useState({ page: 1 })
  const [result, setResult] = useState<MemorySegmentsListData | null>(null)
  const [error, setError] = useState('')
  const [action, setAction] = useState<SegmentAction | null>(null)

  useLayoutEffect(() => { backRef.current?.focus() }, [])

  useEffect(() => {
    let ignore = false
    setLibraryError('')
    getMemoryLibrary(workspaceId, appId, libraryId)
      .then(({ data }) => {
        if (ignore) return
        if (data.data?.id !== libraryId) throw new Error('记忆库不存在或无权访问。')
        setLibrary(data.data)
      })
      .catch((err) => {
        if (!ignore) setLibraryError(getApiErrorMessage(err, '加载记忆库失败'))
      })
    return () => { ignore = true }
  }, [workspaceId, appId, libraryId, attempt])

  useEffect(() => {
    let ignore = false
    setResult(null)
    setError('')
    listMemoryLibrarySegments(workspaceId, appId, libraryId, request)
      .then(({ data }) => {
        if (!data.data) throw new Error('未收到记忆分段列表')
        if (!ignore) setResult(data.data)
      })
      .catch((err) => {
        if (!ignore) setError(getApiErrorMessage(err, '加载分段失败'))
      })
    return () => { ignore = true }
  }, [workspaceId, appId, libraryId, request])

  const pager = result?.pager
  const segments = result?.segments ?? []
  const page = pager?.CurrentPage ?? request.page

  function reloadAfterSave(kind: SegmentAction['kind']) {
    setAction(null)
    if (kind === 'create') setRequest({ page: 1 })
    else if (kind === 'delete' && segments.length === 1) setRequest({ page: Math.max(1, page - 1) })
    else setRequest({ page })
  }

  return (
    <section className="mem-view" aria-label="记忆库详情">
      <div className="mem-toolbar">
        <button type="button" ref={backRef} className="mem-back" onClick={onBack}>
          <ArrowLeft size={16} aria-hidden />返回列表
        </button>
        <ChevronRight size={14} aria-hidden />
        <h3>记忆分段{pager && <span className="mem-count">{pager.TotalCount}</span>}</h3>
        <button type="button" className="btn btn-primary btn-sm" onClick={() => setAction({ kind: 'create' })}
          disabled={!library || !result}>
          <Plus size={16} aria-hidden />创建分段
        </button>
      </div>
      {!library ? (
        <MemoryFeedback loading={!libraryError} error={libraryError} onRetry={() => setAttempt(attempt + 1)} />
      ) : (
        <>
          <dl className="mem-library-info">
            <div><dt>作用域</dt><dd><MemoryScope scope={library.scope} /></dd></div>
            <div><dt>来源类型</dt><dd><MemorySource type={library.source_type} /></dd></div>
            <div><dt>来源 ID</dt><dd><SourceId value={library.source_id} /></dd></div>
          </dl>
          {error || !result || !segments.length ? (
            <MemoryFeedback loading={!result && !error} error={error} onRetry={() => setRequest({ page })}>
              暂无记忆分段
            </MemoryFeedback>
          ) : (
            <ul className="mem-segments">
              {segments.map((segment, index) => {
                const position = segment.position ?? (page - 1) * (pager?.PerPage ?? 15) + index + 1
                const keywords = getSegmentKeywords(segment)
                const chars = typeof segment.word_count === 'number' && segment.word_count >= 0
                  ? segment.word_count : Array.from(segment.content ?? '').length
                const edit = (kind: 'edit' | 'delete') => {
                  if (segment.id) setAction({ kind, id: segment.id, position, segment })
                }
                return (
                  <li className="mem-segment" key={segment.id ?? position}>
                    <header>
                      <div className="mem-tags">
                        <strong>分段 #{position}</strong>
                        {segment.memory_type && (
                          <span className="mem-tag mem-tag-type">{MEMORY_TYPES[segment.memory_type] ?? segment.memory_type}</span>
                        )}
                        {segment.segment_type && (
                          <span className="mem-tag">{SEGMENT_TYPES[segment.segment_type] ?? segment.segment_type}</span>
                        )}
                        {segment.is_summary && <span className="mem-tag mem-tag-summary">摘要</span>}
                      </div>
                      <button type="button" className="mem-icon-btn" title="编辑分段" aria-label="编辑分段"
                        disabled={!segment.id} onClick={() => edit('edit')}>
                        <Pencil size={15} aria-hidden />
                      </button>
                      <button type="button" className="mem-icon-btn mem-danger" title="删除分段" aria-label="删除分段"
                        disabled={!segment.id} onClick={() => edit('delete')}>
                        <Trash2 size={15} aria-hidden />
                      </button>
                    </header>
                    <p>{segment.content}</p>
                    <footer>
                      {keywords.length > 0 && (
                        <div className="mem-tags" aria-label="关键词">
                          {keywords.map((word) => <span key={word} className="keyword-chip" title={word}>{word}</span>)}
                        </div>
                      )}
                      <span className="mem-segment-stats">
                        {chars} 字{typeof segment.tokens === 'number' && ` · ${segment.tokens} tokens`}
                        {segment.updated_at && <> · 更新于 <MemoryTime value={segment.updated_at} /></>}
                      </span>
                    </footer>
                  </li>
                )
              })}
            </ul>
          )}
          {pager && pager.TotalPage > 1 && (
            <SegmentPages page={page} total={pager.TotalPage} onChange={(page) => setRequest({ page })} />
          )}
        </>
      )}
      {action && (
        <SegmentDialog
          workspaceId={workspaceId}
          appId={appId}
          libraryId={libraryId}
          action={action}
          onDismiss={() => setAction(null)}
          onSaved={() => reloadAfterSave(action.kind)}
        />
      )}
    </section>
  )
}

function SourceId({ value }: { value?: string }) {
  const [feedback, setFeedback] = useState('')
  useEffect(() => {
    if (!feedback) return
    const timer = window.setTimeout(() => setFeedback(''), 2000)
    return () => window.clearTimeout(timer)
  }, [feedback])

  async function copy() {
    if (!value) return
    try {
      await navigator.clipboard.writeText(value)
      setFeedback('已复制')
    } catch {
      setFeedback('请手动复制')
    }
  }

  return (
    <>
      <span className="mem-id">{value || '—'}</span>
      {value && (
        <button type="button" className="mem-icon-btn" title="复制来源 ID" aria-label="复制来源 ID"
          onClick={() => void copy()}>
          {feedback === '已复制' ? <Check size={15} aria-hidden /> : <Copy size={15} aria-hidden />}
        </button>
      )}
      {feedback && <span role="status">{feedback}</span>}
    </>
  )
}

function SegmentPages({ page, total, onChange }: { page: number; total: number; onChange: (n: number) => void }) {
  const pages: Array<number | string> = []
  const start = Math.max(1, page - 2)
  const end = Math.min(total, page + 2)
  if (start > 1) pages.push(1)
  if (start > 2) pages.push('before')
  for (let n = start; n <= end; n++) pages.push(n)
  if (end < total - 1) pages.push('after')
  if (end < total) pages.push(total)
  return (
    <nav className="pagination pagination--in-card" aria-label="记忆分段分页">
      <button type="button" disabled={page === 1} onClick={() => onChange(page - 1)}>上一页</button>
      <div className="pagination-pages">
        {pages.map((n) => typeof n === 'string' ? <span key={n}>…</span> : (
          <button type="button" key={n} className={`pagination-page-btn${n === page ? ' active' : ''}`}
            aria-current={n === page ? 'page' : undefined} onClick={() => onChange(n)}>{n}</button>
        ))}
      </div>
      <span className="pagination-info">第 {page} / {total} 页</span>
      <button type="button" disabled={page === total} onClick={() => onChange(page + 1)}>下一页</button>
    </nav>
  )
}

function SegmentDialog({ workspaceId, appId, libraryId, action, onDismiss, onSaved }: LibraryProps & {
  action: SegmentAction
  onDismiss: () => void
  onSaved: () => void
}) {
  const [content, setContent] = useState(action.kind === 'edit' ? action.segment.content ?? '' : '')
  const [keywords, setKeywords] = useState(() => action.kind === 'edit' ? getSegmentKeywords(action.segment) : [])
  const [draft, setDraft] = useState('')
  const [segmentType, setSegmentType] = useState('short_lean')
  const [memoryType, setMemoryType] = useState('short_term')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const deleting = action.kind === 'delete'
  const title = action.kind === 'create' ? '创建分段' : deleting ? '确认删除分段？' : `编辑分段 #${action.position}`
  const submitLabel = deleting ? '删除' : action.kind === 'create' ? '创建' : '保存'

  function addKeyword() {
    const word = draft.trim()
    if (word && !keywords.includes(word) && keywords.length < 50) setKeywords([...keywords, word])
    setDraft('')
  }

  async function submit(event: FormEvent) {
    event.preventDefault()
    if (busy || (!deleting && !content.trim())) return
    setBusy(true)
    setError('')
    try {
      if (action.kind === 'delete') {
        await deleteMemoryLibrarySegment(workspaceId, appId, libraryId, action.id)
      } else if (action.kind === 'edit') {
        await updateMemoryLibrarySegment(workspaceId, appId, libraryId, action.id, { content: content.trim(), keywords })
      } else {
        await createMemoryLibrarySegment(workspaceId, appId, libraryId, {
          content: content.trim(),
          keywords: keywords.length ? keywords : undefined,
          segment_type: segmentType,
          memory_type: memoryType,
        })
      }
      onSaved()
    } catch (err) {
      setError(getApiErrorMessage(err, `${submitLabel}失败`))
      setBusy(false)
    }
  }

  return (
    <MemoryDialog className={deleting ? 'mem-delete-dialog' : 'mem-edit-dialog'} title={title}
      busy={busy} onDismiss={onDismiss}>
      <form className="mem-form" onSubmit={submit}>
        {action.kind === 'delete' ? (
          <p>将删除分段 #{action.position} 及其向量索引，删除后无法恢复。</p>
        ) : (
          <div className="mem-form-body">
            <fieldset disabled={busy}>
              {action.kind === 'create' && (
                <>
                  <p>创建分段需要先配置向量模型。</p>
                  <div className="mem-selects form-group">
                    <div>
                      <label htmlFor="mem-segment-type">分段类型</label>
                      <Select
                        id="mem-segment-type"
                        value={segmentType}
                        options={Object.entries(SEGMENT_TYPES).map(([value, label]) => ({ value, label }))}
                        disabled={busy}
                        onChange={setSegmentType}
                      />
                    </div>
                    <div>
                      <label htmlFor="mem-memory-type">记忆类型</label>
                      <Select
                        id="mem-memory-type"
                        value={memoryType}
                        options={Object.entries(MEMORY_TYPES).map(([value, label]) => ({ value, label }))}
                        disabled={busy}
                        onChange={setMemoryType}
                      />
                    </div>
                  </div>
                </>
              )}
              <label htmlFor="mem-segment-content">分段内容</label>
              <textarea
                id="mem-segment-content"
                className="settings-textarea"
                rows={6}
                value={content}
                placeholder="请输入分段内容"
                onChange={(e) => setContent(e.target.value)}
              />
              <label htmlFor="mem-keyword">关键词 <span>{keywords.length} / 50</span></label>
              <div className="mem-keywords">
                {keywords.map((word) => (
                  <span key={word} className="keyword-chip keyword-chip--editable">
                    {word}
                    <button type="button" className="keyword-chip-remove" aria-label={`删除关键词 ${word}`}
                      onClick={() => setKeywords(keywords.filter((item) => item !== word))}>
                      <X size={13} aria-hidden />
                    </button>
                  </span>
                ))}
                <input
                  id="mem-keyword"
                  placeholder="输入关键词，按回车添加"
                  autoComplete="off"
                  disabled={keywords.length >= 50}
                  value={draft}
                  onChange={(e) => setDraft(e.target.value)}
                  onBlur={addKeyword}
                  onKeyDown={(e) => {
                    if (e.nativeEvent.isComposing) return
                    if (e.key === 'Enter') {
                      e.preventDefault()
                      addKeyword()
                    } else if (e.key === 'Escape' && draft) {
                      e.preventDefault()
                      setDraft('')
                    }
                  }}
                />
              </div>
            </fieldset>
          </div>
        )}
        {error && <p role="alert" className="mem-error">{error}</p>}
        <div className="mem-actions">
          <button type="button" className="btn btn-secondary" disabled={busy} onClick={onDismiss}>取消</button>
          <button type="submit" className={`btn ${deleting ? 'btn-danger' : 'btn-primary'}`}
            disabled={busy || (!deleting && !content.trim())}>
            {busy ? `${submitLabel}中…` : submitLabel}
          </button>
        </div>
      </form>
    </MemoryDialog>
  )
}
