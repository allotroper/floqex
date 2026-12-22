import { useEffect, useLayoutEffect, useRef, useState } from 'react'
import {
  Brain, CheckCircle2, ChevronRight, CircleDashed, Library, RefreshCw, Search, Settings2, X,
} from 'lucide-react'
import { workspaceApi, type Provider } from '@/api/workspace'
import {
  getMemoryConfig,
  listMemoryLibraries,
  updateMemoryEmbeddingModel,
  type AppMemoryConfig,
  type MemoryLibrariesListData,
} from '@/api/memory'
import { getApiErrorMessage } from '@/api/client'
import MemoryDialog, { MemoryFeedback } from './MemoryDialog'
import { MemoryScope, MemorySource, MemoryTime } from './MemoryLibraryFields'
import MemoryLibrarySegmentsPanel from './MemoryLibrarySegmentsPanel'
import Pagination from './Pagination'
import WorkspaceGroupedModelSelect, { type ProviderModelSelection } from './WorkspaceGroupedModelSelect'
import './memory-management.css'

type Props = { workspaceId: string; appId: string }

export default function MemoryManagement({ workspaceId, appId }: Props) {
  const [open, setOpen] = useState(false)

  return (
    <>
      <button
        type="button"
        className="btn btn-secondary btn-sm mem-mgmt-toolbar-btn"
        aria-haspopup="dialog"
        onClick={() => setOpen(true)}
      >
        <Brain size={15} className="mem-mgmt-toolbar-icon" aria-hidden />
        记忆管理
      </button>
      {open && (
        <MemoryWindow
          key={`${workspaceId}:${appId}`}
          workspaceId={workspaceId}
          appId={appId}
          onClose={() => setOpen(false)}
        />
      )}
    </>
  )
}

function MemoryWindow({ workspaceId, appId, onClose }: Props & { onClose: () => void }) {
  const [tab, setTab] = useState<'libraries' | 'model'>('libraries')
  const [libraryId, setLibraryId] = useState('')
  const [saving, setSaving] = useState(false)
  const rowRef = useRef<HTMLButtonElement | null>(null)

  useLayoutEffect(() => {
    if (libraryId) return
    if (tab === 'libraries') rowRef.current?.focus({ preventScroll: true })
    rowRef.current = null
  }, [libraryId, tab])

  return (
    <MemoryDialog
      className={tab === 'model' ? 'mem-model-dialog' : 'mem-library-dialog'}
      title="记忆管理"
      icon={<Brain size={20} aria-hidden />}
      busy={saving}
      onDismiss={onClose}
      onEscape={libraryId ? () => setLibraryId('') : onClose}
      navigation={
        <nav className="mem-nav" aria-label="记忆管理导航">
          <button
            type="button"
            aria-current={tab === 'libraries' ? 'page' : undefined}
            disabled={saving}
            onClick={() => { setTab('libraries'); setLibraryId('') }}
          >
            <Library size={16} aria-hidden />记忆库列表
          </button>
          <button
            type="button"
            aria-current={tab === 'model' ? 'page' : undefined}
            onClick={() => { setTab('model'); setLibraryId('') }}
          >
            <Settings2 size={16} aria-hidden />模型配置
          </button>
        </nav>
      }
    >
      <MemoryLibraries
        workspaceId={workspaceId}
        appId={appId}
        hidden={tab !== 'libraries' || !!libraryId}
        onOpen={(id, button) => {
          rowRef.current = button
          setLibraryId(id)
        }}
      />
      {libraryId && (
        <MemoryLibrarySegmentsPanel
          key={libraryId}
          workspaceId={workspaceId}
          appId={appId}
          libraryId={libraryId}
          onBack={() => setLibraryId('')}
        />
      )}
      {tab === 'model' && (
        <MemoryModel workspaceId={workspaceId} appId={appId} saving={saving} setSaving={setSaving} />
      )}
    </MemoryDialog>
  )
}

function MemoryLibraries({ workspaceId, appId, hidden, onOpen }: Props & {
  hidden: boolean
  onOpen: (id: string, button: HTMLButtonElement) => void
}) {
  const [draft, setDraft] = useState('')
  const [query, setQuery] = useState({ page: 1, source_id: '' })
  const [result, setResult] = useState<MemoryLibrariesListData | null>(null)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const searchRef = useRef<HTMLInputElement>(null)

  useEffect(() => {
    let ignore = false
    setLoading(true)
    setError('')
    listMemoryLibraries(workspaceId, appId, query)
      .then(({ data }) => {
        if (!ignore) setResult(data.data)
      })
      .catch((err) => {
        if (!ignore) setError(getApiErrorMessage(err, '加载记忆库失败'))
      })
      .finally(() => {
        if (!ignore) setLoading(false)
      })
    return () => { ignore = true }
  }, [workspaceId, appId, query])

  function clearSearch() {
    setDraft('')
    if (query.source_id) setQuery({ page: 1, source_id: '' })
    searchRef.current?.focus()
  }

  const refresh = () => setQuery({ ...query })
  const pager = result?.pager
  const rows = result?.libraries ?? []

  return (
    <section className="mem-view" hidden={hidden} aria-label="记忆库列表">
      <div className="mem-toolbar">
        <form className="mem-query" onSubmit={(event) => {
          event.preventDefault()
          setQuery({ page: 1, source_id: draft.trim() })
        }}>
          <div className="mem-search">
            <Search size={16} aria-hidden />
            <input
              ref={searchRef}
              type="search"
              aria-label="按来源 ID 查询"
              autoComplete="off"
              placeholder="输入来源 ID 精确查询"
              value={draft}
              onChange={(event) => {
                if (event.target.value) setDraft(event.target.value)
                else clearSearch()
              }}
            />
            {(draft || query.source_id) && (
              <button type="button" className="mem-icon-btn" aria-label="清空查询" onClick={clearSearch}>
                <X size={15} aria-hidden />
              </button>
            )}
          </div>
          <button type="submit" className="btn btn-primary btn-sm">查询</button>
        </form>
        {pager && !loading && !error && <span className="mem-total">共 {pager.TotalCount} 个记忆库</span>}
        <button type="button" className="btn btn-secondary btn-sm mem-refresh" aria-label="刷新" title="刷新"
          disabled={loading} onClick={refresh}>
          <RefreshCw size={15} aria-hidden />
        </button>
      </div>
      {loading || error || !rows.length ? (
        <MemoryFeedback loading={loading} error={error} onRetry={refresh}>
          {query.source_id ? (
            <>未找到该来源 ID 的记忆库<button type="button" className="btn btn-secondary btn-sm" onClick={clearSearch}>查看全部</button></>
          ) : '暂无记忆库，工作流写入记忆后会显示在这里。'}
        </MemoryFeedback>
      ) : (
        <>
          <div className="mem-libraries">
            <div className="mem-columns mem-column-head" aria-hidden>
              <span>作用域</span><span>来源类型</span><span>来源 ID</span><span>更新时间</span>
            </div>
            {rows.map((row) => (
              <button
                type="button"
                key={row.id ?? `${row.scope}-${row.source_type}-${row.source_id}`}
                className="mem-columns mem-library-row"
                disabled={!row.id}
                onClick={(event) => row.id && onOpen(row.id, event.currentTarget)}
              >
                <MemoryScope scope={row.scope} />
                <MemorySource type={row.source_type} />
                <span className="mem-id"><span>来源 ID </span>{row.source_id || '—'}</span>
                <span className="mem-updated"><span>更新于 </span><MemoryTime value={row.updated_at} /></span>
                <ChevronRight size={16} aria-hidden />
              </button>
            ))}
          </div>
          {pager && pager.TotalPage > 1 && (
            <Pagination
              variant="inline"
              currentPage={pager.CurrentPage}
              totalPages={pager.TotalPage}
              onPageChange={(page) => setQuery({ ...query, page })}
            />
          )}
        </>
      )}
    </section>
  )
}

function modelSelection(config: AppMemoryConfig): ProviderModelSelection | undefined {
  if (!config?.embedding_provider_id || !config.embedding_provider_model_id) return
  return {
    provider_id: config.embedding_provider_id,
    model_id: config.embedding_provider_model_id,
    model_name: config.embedding_model_name,
  }
}

function MemoryModel({ workspaceId, appId, saving, setSaving }: Props & {
  saving: boolean
  setSaving: (saving: boolean) => void
}) {
  const [providers, setProviders] = useState<Provider[]>([])
  const [embedding, setEmbedding] = useState<ProviderModelSelection>()
  const [saved, setSaved] = useState<ProviderModelSelection>()
  const [loading, setLoading] = useState(true)
  const [attempt, setAttempt] = useState(0)
  const [loadError, setLoadError] = useState('')
  const [saveError, setSaveError] = useState('')

  useEffect(() => {
    let ignore = false
    setLoading(true)
    setLoadError('')
    Promise.all([
      workspaceApi.getProviders(workspaceId, { model_type: 'text-embedding' }),
      getMemoryConfig(workspaceId, appId),
    ]).then(([list, config]) => {
      if (ignore) return
      setProviders(list.data.data ?? [])
      const selection = modelSelection(config.data.data)
      setSaved(selection)
      setEmbedding(selection)
    }).catch((err) => {
      if (!ignore) setLoadError(getApiErrorMessage(err, '加载模型配置失败'))
    }).finally(() => {
      if (!ignore) setLoading(false)
    })
    return () => { ignore = true }
  }, [workspaceId, appId, attempt])

  async function save() {
    if (saving || !embedding?.provider_id || !embedding.model_id) return
    setSaving(true)
    setSaveError('')
    try {
      const { data } = await updateMemoryEmbeddingModel(workspaceId, appId, {
        embedding_provider_id: embedding.provider_id,
        embedding_provider_model_id: embedding.model_id,
      })
      const selection = modelSelection(data.data)
      if (!selection) throw new Error('保存后未收到向量模型配置')
      setSaved(selection)
      setEmbedding(selection)
    } catch (err) {
      setSaveError(getApiErrorMessage(err, '保存失败'))
    } finally {
      setSaving(false)
    }
  }

  if (loading || loadError) {
    return <MemoryFeedback loading={loading} error={loadError} onRetry={() => setAttempt(attempt + 1)} />
  }
  const changed = saved?.model_id !== embedding?.model_id || saved?.provider_id !== embedding?.provider_id
  return (
    <div className="mem-model">
      <h3>向量模型</h3>
      <p>将记忆内容转换为向量，用于写入和检索记忆。</p>
      <WorkspaceGroupedModelSelect
        workspaceId={workspaceId}
        providers={providers}
        modelType="text-embedding"
        label=""
        placeholder="请选择向量模型"
        value={embedding}
        disabled={saving}
        onChange={(next) => { setEmbedding(next); setSaveError('') }}
        onProvidersUpdated={setProviders}
      />
      {saveError && <p role="alert" className="mem-error">{saveError}</p>}
      <div className="mem-actions">
        <span role="status" className="mem-model-status">
          {saved ? <><CheckCircle2 size={16} color="var(--color-success)" aria-hidden />已保存 {saved.model_name}</>
            : <><CircleDashed size={16} aria-hidden />尚未配置</>}
        </span>
        <button type="button" className="btn btn-primary" disabled={saving || !embedding?.model_id || !changed}
          onClick={() => void save()}>
          {saving ? '保存中…' : '保存配置'}
        </button>
      </div>
    </div>
  )
}
