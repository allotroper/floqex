import { useEffect, useId, useRef, useState } from 'react'
import { ArrowRight, ChevronDown, History, LoaderCircle, MessageSquare, X } from 'lucide-react'
import { workspaceApi, type PlazaChatConversation, type PlazaConversationsData } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'
import './plaza-history.css'

function historyTime(iso?: string) {
  if (!iso) return ''
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return ''
  const today = new Date()
  if (date.toDateString() === today.toDateString()) {
    return date.toLocaleTimeString('zh-CN', { hour: '2-digit', minute: '2-digit', hour12: false })
  }
  const yesterday = new Date(today)
  yesterday.setDate(today.getDate() - 1)
  if (date.toDateString() === yesterday.toDateString()) return '昨天'
  return date.toLocaleDateString('zh-CN', {
    year: date.getFullYear() === today.getFullYear() ? undefined : 'numeric',
    month: '2-digit', day: '2-digit',
  })
}

interface HistoryPage extends PlazaConversationsData {
  scope: string
  page: number
  loading: boolean
  error: string
}

export function usePlazaHistory(workspaceId: string, appId: string, revision: number, active: boolean) {
  const scope = active && workspaceId && appId ? `${workspaceId}:${appId}:${revision}` : ''
  const [saved, setSaved] = useState<HistoryPage>()
  // 切换智能体或历史版本后，在请求发出前就隐藏旧列表。
  const current = saved?.scope === scope ? saved : undefined
  const { page = 1, loading = !!scope, conversations = [], error = '', pager } = current ?? {}
  const hasMore = !!pager && pager.CurrentPage < pager.TotalPage

  useEffect(() => {
    if (!scope) {
      setSaved(undefined)
      return
    }
    if (!loading) return
    if (page === 1) setSaved(undefined)
    const controller = new AbortController()
    const { signal } = controller
    workspaceApi.listPlazaConversations(workspaceId, appId, page, 15, signal)
      .then(({ data }) => {
        if (signal.aborted) return
        const rows = data.data?.conversations ?? []
        if (rows.some(row => !row.id || (row.workspace_id && row.workspace_id !== workspaceId) ||
          (row.app_id && row.app_id !== appId))) throw new Error('历史对话与当前智能体不匹配')
        setSaved(previous => {
          const earlier = page > 1 && previous?.scope === scope ? previous.conversations : []
          const byId = new Map(earlier.map(row => [row.id, row]))
          for (const row of rows) byId.set(row.id, row)
          return { scope, page, loading: false, error: '', conversations: [...byId.values()], pager: data.data?.pager }
        })
      })
      .catch(err => {
        if (signal.aborted) return
        const error = getApiErrorMessage(err, '加载历史对话失败')
        setSaved(previous => ({
          ...(previous?.scope === scope ? previous : { conversations: [] }),
          scope, page, loading: false, error,
        }))
      })
    return () => controller.abort()
  }, [workspaceId, appId, scope, page, loading])

  function loadMore() {
    if (current && !loading && !error && pager && hasMore) {
      setSaved({ ...current, page: pager.CurrentPage + 1, loading: true })
    }
  }

  function retry() {
    if (current && error) setSaved({ ...current, error: '', loading: true })
  }

  return { scope, conversations, loading, error, hasMore, loadMore, retry }
}

interface Props {
  history: ReturnType<typeof usePlazaHistory>
  conversationId: string
  disabled: boolean
  onHide: () => void
  onOpen: (row: PlazaChatConversation) => void
}

function ConversationRow({ row, selected, disabled, onOpen, recent }: Pick<Props, 'disabled' | 'onOpen'> & {
  row: PlazaChatConversation
  selected?: boolean
  recent?: boolean
}) {
  const title = row.title?.trim() || '未命名会话'
  const stamp = row.last_message_at || row.created_at
  const time = historyTime(stamp)
  const Icon = recent ? History : MessageSquare
  return (
    <button type="button" className="plaza-history-row" title={title} disabled={disabled}
      aria-current={selected ? 'true' : undefined} onClick={() => onOpen(row)}>
      <Icon size={15} aria-hidden />
      <span>{title}</span>
      {stamp && time && <time dateTime={stamp} title={new Date(stamp).toLocaleString('zh-CN', { hour12: false })}>{time}</time>}
    </button>
  )
}

export function RecentConversations({ history, disabled, onOpen, onShowAll }: Pick<Props, 'history' | 'disabled' | 'onOpen'> & {
  onShowAll: () => void
}) {
  if (!history.conversations.length) return null
  return (
    <section className="plaza-recent-list" aria-label="最近对话">
      <header className="plaza-recent-heading">
        <h3>最近对话</h3>
        <button type="button" className="plaza-recent-all" onClick={onShowAll} aria-haspopup="dialog">
          查看全部<ArrowRight size={14} aria-hidden />
        </button>
      </header>
      {history.conversations.slice(0, 3).map(row => (
        <ConversationRow key={row.id} row={row} recent disabled={disabled} onOpen={onOpen} />
      ))}
    </section>
  )
}

function HistoryStatus({ history }: Pick<Props, 'history'>) {
  const { conversations, loading, error, hasMore, loadMore, retry } = history
  if (loading) return <p className="plaza-history-hint" role="status"><LoaderCircle className="plaza-spin" size={15} aria-hidden />加载中…</p>
  if (error) return (
    <div className="plaza-history-error" role="alert">
      {error}
      <button type="button" className="plaza-history-action" onClick={retry}>重试</button>
    </div>
  )
  if (hasMore) return <button className="plaza-history-action" type="button" onClick={loadMore}>加载更多</button>
  if (!conversations.length) return <p className="plaza-history-hint"><History size={18} aria-hidden />暂无历史对话</p>
  return null
}

const DIRECTORY_LIMIT = 4

export function DirectoryHistory({ history, conversationId, disabled, onOpen, onShowAll }: Omit<Props, 'onHide'> & {
  onShowAll: () => void
}) {
  const [expanded, setExpanded] = useState(true)
  const listId = useId()
  const section = useRef<HTMLElement>(null)
  const rows = history.conversations.slice(0, DIRECTORY_LIMIT)
  const selected = history.conversations.findIndex(row => row.id === conversationId)
  if (selected >= DIRECTORY_LIMIT) rows[DIRECTORY_LIMIT - 1] = history.conversations[selected]
  const more = history.hasMore || history.conversations.length > DIRECTORY_LIMIT

  useEffect(() => {
    if (expanded) section.current?.scrollIntoView({ block: 'nearest' })
  }, [expanded, rows.length])

  return (
    <section className="plaza-directory-history" ref={section} aria-label="历史会话">
      <div className="plaza-directory-history-bar">
        <button className="plaza-history-toggle" type="button" onClick={() => setExpanded(value => !value)}
          aria-expanded={expanded} aria-controls={listId}>
          <ChevronDown size={14} aria-hidden />历史会话
        </button>
        {expanded && more && (
          <button type="button" className="plaza-recent-all" onClick={onShowAll} aria-haspopup="dialog">
            查看全部<ArrowRight size={13} aria-hidden />
          </button>
        )}
      </div>
      <div className="plaza-directory-history-list" id={listId} hidden={!expanded}>
        {rows.map(row => (
          <ConversationRow key={row.id} row={row} selected={row.id === conversationId} disabled={disabled} onOpen={onOpen} />
        ))}
        {!rows.length && <HistoryStatus history={history} />}
      </div>
    </section>
  )
}

export default function PlazaChatHistory({ history, conversationId, disabled, onHide, onOpen }: Props) {
  const { conversations, loadMore } = history
  return (
    <section className="plaza-history-panel" aria-label="历史对话">
      <header className="plaza-history-heading">
        <h2>历史对话</h2>
        <button type="button" className="plaza-icon-btn" onClick={onHide} aria-label="关闭历史对话" title="关闭">
          <X size={18} aria-hidden />
        </button>
      </header>
      <div key={history.scope} className="plaza-history-scroll" onScroll={event => {
        const el = event.currentTarget
        if (el.scrollTop + el.clientHeight >= el.scrollHeight - 56) loadMore()
      }}>
        {conversations.map(row => (
          <ConversationRow key={row.id} row={row} selected={row.id === conversationId} disabled={disabled} onOpen={onOpen} />
        ))}
        <HistoryStatus history={history} />
      </div>
    </section>
  )
}
