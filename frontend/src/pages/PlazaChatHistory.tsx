import { useEffect, useState } from 'react'
import { ArrowLeft, LoaderCircle, MessageSquare, PanelLeftClose, SquarePen, X } from 'lucide-react'
import { Link } from 'react-router-dom'
import { workspaceApi, type PlazaChatConversation, type PlazaConversationsData } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'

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

interface Props {
  workspaceId: string
  appId: string
  conversationId: string
  disabled: boolean
  drawer: boolean
  onHide: () => void
  onNew: () => void
  onOpen: (row: PlazaChatConversation) => void
}

export default function PlazaChatHistory({
  workspaceId, appId, conversationId, disabled, drawer, onHide, onNew, onOpen,
}: Props) {
  const [request, setRequest] = useState({ page: 1 })
  const [list, setList] = useState<PlazaConversationsData>({ conversations: [] })
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const { conversations, pager } = list
  const hasMore = !!pager && pager.CurrentPage < pager.TotalPage

  useEffect(() => {
    let ignore = false
    setLoading(true)
    setError('')
    workspaceApi.listPlazaConversations(workspaceId, appId, request.page, 15)
      .then(({ data }) => {
        if (ignore) return
        const rows = data.data?.conversations ?? []
        setList((previous) => {
          const current = request.page === 1 ? [] : previous.conversations
          const byId = new Map(current.map((row) => [row.id, row]))
          for (const row of rows) byId.set(row.id, row)
          return { conversations: [...byId.values()], pager: data.data?.pager }
        })
      })
      .catch((err) => {
        if (!ignore) setError(getApiErrorMessage(err, '加载历史对话失败'))
      })
      .finally(() => {
        if (!ignore) setLoading(false)
      })
    return () => { ignore = true }
  }, [workspaceId, appId, request])

  function loadMore() {
    if (!loading && !error && pager && hasMore) setRequest({ page: pager.CurrentPage + 1 })
  }

  return (
    <aside className="plaza-chat-sidebar" aria-label="历史对话">
      <div className="plaza-history-top">
        <Link to="/plaza"><ArrowLeft size={16} aria-hidden />返回广场</Link>
        <button type="button" className="plaza-icon-btn" onClick={onHide}
          aria-label={drawer ? '关闭历史对话' : '收起历史对话'} title={drawer ? '关闭' : '收起历史对话'}>
          {drawer ? <X size={18} aria-hidden /> : <PanelLeftClose size={17} aria-hidden />}
        </button>
      </div>
      <button className="btn btn-primary plaza-new" type="button" disabled={disabled} onClick={onNew}>
        <SquarePen size={16} aria-hidden />开始新对话
      </button>
      <h2>历史对话</h2>
      <div className="plaza-history-scroll" onScroll={(event) => {
        const el = event.currentTarget
        if (el.scrollTop + el.clientHeight >= el.scrollHeight - 56) loadMore()
      }}>
        {conversations.map((row) => {
          const title = row.title?.trim() || '未命名会话'
          const stamp = row.last_message_at || row.created_at
          const time = historyTime(stamp)
          return (
            <button
              type="button"
              key={row.id}
              className="plaza-chat-conv-item"
              aria-current={conversationId === row.id ? 'true' : undefined}
              disabled={disabled}
              title={title}
              onClick={() => onOpen(row)}
            >
              <MessageSquare size={15} aria-hidden />
              <span>{title}</span>
              {time && <time dateTime={stamp}>{time}</time>}
            </button>
          )
        })}
        {loading ? (
          <p className="plaza-hint" role="status"><LoaderCircle size={15} className="plaza-spin" aria-hidden />加载中…</p>
        ) : error ? (
          <div className="plaza-chat-error" role="alert">
            {error}
            <button type="button" onClick={() => setRequest({ ...request })}>重试</button>
          </div>
        ) : hasMore ? (
          <button className="plaza-load-more" type="button" onClick={loadMore}>加载更多</button>
        ) : !conversations.length && (
          <p className="plaza-hint">暂无历史对话</p>
        )}
      </div>
    </aside>
  )
}
