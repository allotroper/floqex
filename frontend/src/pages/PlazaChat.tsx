import { FormEvent, Fragment, useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { Link, useParams } from 'react-router-dom'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import {
  workspaceApi,
  type Pager,
  type PlazaChatConversation,
  type PlazaChatMessage,
  type PlazaConversationDetailData,
  type PlazaConversationsData,
  type ReleasedApp,
} from '@/api/workspace'
import { getApiErrorMessage, type ApiResponse } from '@/api/client'

type ChatMessage = {
  id: string
  role: 'assistant' | 'user'
  content: string
  /** ISO 8601，来自服务端 created_at 或本地发送时刻 */
  sentAt?: string
  nodeEvents?: RunNodeEvent[]
}

type RunNodeEvent = {
  node_id: string
  node_type: string
  title: string
  status: 'running' | 'succeeded' | 'failed'
  elapsed_time?: number
  error?: string
}

type StartInputField = {
  name: string
  type: string
  value: string
}

function AssistantAvatar() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <rect x="5" y="4" width="14" height="14" rx="3" />
      <path d="M9 12h6" />
      <path d="M12 9v6" />
      <path d="M9 20h6" />
    </svg>
  )
}

function UserAvatar() {
  return (
    <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <circle cx="12" cy="8" r="3" />
      <path d="M5 20a7 7 0 0 1 14 0" />
    </svg>
  )
}

const REDACTED_THINKING_OPEN = '<think>'
const REDACTED_THINKING_CLOSE = '</think>'

function parseRedactedThinking(text: string): { thinking: string | null; content: string; isThinking: boolean } {
  const idx = text.indexOf(REDACTED_THINKING_OPEN)
  if (idx === -1) return { thinking: null, content: text, isThinking: false }
  const afterOpen = idx + REDACTED_THINKING_OPEN.length
  const endIdx = text.indexOf(REDACTED_THINKING_CLOSE, afterOpen)
  const before = text.slice(0, idx)
  if (endIdx === -1) {
    const t = text.slice(afterOpen).trimStart()
    return { thinking: t || null, content: before, isThinking: true }
  }
  const t = text.slice(afterOpen, endIdx).trim()
  const after = text.slice(endIdx + REDACTED_THINKING_CLOSE.length).trimStart()
  return { thinking: t || null, content: before + after, isThinking: false }
}

function isVideoUrl(url: string): boolean {
  const u = url.split('?')[0].toLowerCase()
  return u.endsWith('.mp4') || u.endsWith('.webm') || u.endsWith('.ogg') || u.endsWith('.mov')
}

function PlazaAssistantMessageBody({ content }: { content: string }) {
  const [thinkExpanded, setThinkExpanded] = useState(true)
  const parsed = useMemo(() => parseRedactedThinking(content), [content])
  const hasThink = Boolean(parsed.thinking)
  const hasContent = Boolean(parsed.content?.trim())
  const prevIsThinkingRef = useRef<boolean | undefined>(undefined)

  useLayoutEffect(() => {
    const prev = prevIsThinkingRef.current
    if (prev === undefined && !parsed.isThinking && hasThink) {
      setThinkExpanded(false)
    } else if (prev === true && parsed.isThinking === false) {
      setThinkExpanded(false)
    }
    prevIsThinkingRef.current = parsed.isThinking
  }, [parsed.isThinking, hasThink])

  if (!hasThink && !hasContent) {
    if (!content) return null
    return (
      <div className="wf-run-stream-content plaza-chat-md">
        <ReactMarkdown
          remarkPlugins={[remarkGfm]}
          components={{
            img: (props) => {
              const { src, alt } = props
              if (!src) return null
              if (isVideoUrl(src)) {
                return <video className="wf-run-media" src={src} controls preload="metadata" />
              }
              return <img className="wf-run-media" src={src} alt={alt || 'image'} loading="lazy" />
            },
          }}
        >
          {content}
        </ReactMarkdown>
      </div>
    )
  }

  return (
    <div className="wf-run-stream plaza-chat-assistant-parsed">
      {hasThink && (
        <div className="wf-run-think">
          <div
            className="wf-run-think-header"
            role="button"
            tabIndex={0}
            onClick={() => setThinkExpanded((v) => !v)}
            onKeyDown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault()
                setThinkExpanded((v) => !v)
              }
            }}
          >
            <svg className="wf-run-think-icon" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
              <path d="M12 2a7 7 0 0 1 7 7c0 2.38-1.19 4.47-3 5.74V17a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1v-2.26C6.19 13.47 5 11.38 5 9a7 7 0 0 1 7-7z" />
              <line x1="9" y1="21" x2="15" y2="21" />
            </svg>
            <span className="wf-run-think-title">{parsed.isThinking ? '思考中…' : '思考过程'}</span>
            {parsed.isThinking && <span className="wf-run-think-dot" />}
            <span className={`wf-run-node-chevron ${thinkExpanded ? 'wf-run-node-chevron--open' : ''}`}>
              <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
                <polyline points="9 18 15 12 9 6" />
              </svg>
            </span>
          </div>
          {thinkExpanded && <div className="wf-run-think-body">{parsed.thinking}</div>}
        </div>
      )}
      {hasContent && (
        <div className="wf-run-stream-content plaza-chat-md">
          <ReactMarkdown
            remarkPlugins={[remarkGfm]}
            components={{
              img: (props) => {
                const { src, alt } = props
                if (!src) return null
                if (isVideoUrl(src)) {
                  return <video className="wf-run-media" src={src} controls preload="metadata" />
                }
                return <img className="wf-run-media" src={src} alt={alt || 'image'} loading="lazy" />
              },
            }}
          >
            {parsed.content}
          </ReactMarkdown>
        </div>
      )}
    </div>
  )
}

function extractStartInputFields(app: ReleasedApp | null): StartInputField[] {
  if (!app) return []
  const cfg = app.override_configs as
    | { workflow?: { graph?: { nodes?: Array<{ slug?: string; inputs?: { data?: Array<{ name?: string; type?: string; value?: unknown }> } }> } } }
    | undefined
  const nodes = cfg?.workflow?.graph?.nodes ?? []
  const startNode = nodes.find((n) => n?.slug === 'start')
  const fields = startNode?.inputs?.data ?? []
  return fields
    .filter((f) => !!f?.name && f.name !== 'text' && f.name !== 'conversation_id')
    .map((f) => ({
      name: String(f.name),
      type: String(f.type ?? 'string'),
      value: f.value == null ? '' : String(f.value),
    }))
}

function conversationListTitle(c: PlazaChatConversation): string {
  const title = c.title?.trim()
  if (title) return title
  const ts = c.last_message_at || c.created_at
  if (ts) {
    try {
      return new Date(ts).toLocaleString(undefined, {
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit',
      })
    } catch {
      return ts
    }
  }
  return '未命名会话'
}

function mergeStartFieldsFromSavedInputs(base: StartInputField[], inputs: unknown): StartInputField[] {
  if (!inputs || typeof inputs !== 'object' || Array.isArray(inputs)) return base
  const obj = inputs as Record<string, unknown>
  return base.map((f) => {
    if (!Object.prototype.hasOwnProperty.call(obj, f.name)) return f
    const v = obj[f.name]
    return { ...f, value: v == null ? '' : String(v) }
  })
}

function mapPlazaHistoryToChat(rows: PlazaChatMessage[]): ChatMessage[] {
  return rows.map((m) => ({
    id: m.id,
    role: m.role === 'assistant' ? 'assistant' : 'user',
    content: m.content ?? '',
    sentAt: m.created_at,
  }))
}

function messageCalendarKey(iso?: string): string {
  if (!iso?.trim()) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  const y = d.getFullYear()
  const m = String(d.getMonth() + 1).padStart(2, '0')
  const day = String(d.getDate()).padStart(2, '0')
  return `${y}-${m}-${day}`
}

function formatPlazaMessageTime(iso?: string): string {
  if (!iso?.trim()) return ''
  const d = new Date(iso)
  if (Number.isNaN(d.getTime())) return ''
  return d.toLocaleTimeString('zh-CN', {
    hour: '2-digit',
    minute: '2-digit',
    hour12: false,
  })
}

/** 日期条中间文案 */
function formatPlazaDateDividerLabel(dateKey: string): string {
  const parts = dateKey.split('-').map((x) => Number(x))
  if (parts.length !== 3 || parts.some((n) => !Number.isFinite(n))) return dateKey
  const [y, mo, da] = parts
  const dt = new Date(y, mo - 1, da)
  if (Number.isNaN(dt.getTime())) return dateKey
  return dt.toLocaleDateString('zh-CN', {
    year: 'numeric',
    month: 'long',
    day: 'numeric',
    weekday: 'short',
  })
}

const PLAZA_MESSAGES_PER_PAGE = 30
const STREAM_SCROLL_TOP_THRESHOLD_PX = 72
const CONV_LIST_BOTTOM_THRESHOLD_PX = 56
const CONV_LIST_LOAD_MORE_COOLDOWN_MS = 450

function oldestPersistedMessageIdForBefore(msgs: ChatMessage[]): string {
  for (const m of msgs) {
    if (/^\d+$/.test(m.id)) return m.id
  }
  return ''
}

export default function PlazaChat() {
  const { currentId } = useWorkspace()
  const { appId = '' } = useParams()

  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [app, setApp] = useState<ReleasedApp | null>(null)
  const [input, setInput] = useState('')
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const [running, setRunning] = useState(false)
  const runningRef = useRef(false)
  const [conversationId, setConversationId] = useState('')
  const [startFields, setStartFields] = useState<StartInputField[]>([])
  const [expandedLogMessageIds, setExpandedLogMessageIds] = useState<string[]>([])
  const [startParamsModalOpen, setStartParamsModalOpen] = useState(false)
  const [convPage, setConvPage] = useState(1)
  const [convList, setConvList] = useState<PlazaChatConversation[]>([])
  const [convPager, setConvPager] = useState<Pager | null>(null)
  const [convListLoading, setConvListLoading] = useState(false)
  const [convListLoadingMore, setConvListLoadingMore] = useState(false)
  const [convListError, setConvListError] = useState('')
  const [convRefreshTrigger, setConvRefreshTrigger] = useState(0)
  const [convMessagesLoading, setConvMessagesLoading] = useState(false)
  const [convDetailError, setConvDetailError] = useState('')
  const [messagesHasMore, setMessagesHasMore] = useState(false)
  const [messagesLoadingOlder, setMessagesLoadingOlder] = useState(false)
  const streamBottomRef = useRef<HTMLDivElement>(null)
  const streamScrollRef = useRef<HTMLDivElement>(null)
  const prependScrollSnapRef = useRef<{ height: number; top: number } | null>(null)
  const messagesRef = useRef<ChatMessage[]>([])
  const conversationIdRef = useRef('')
  const messagesHasMoreRef = useRef(false)
  const messagesLoadingOlderRef = useRef(false)
  const olderFetchCooldownRef = useRef(0)
  const convMessagesLoadingRef = useRef(false)
  const convListScrollRef = useRef<HTMLDivElement>(null)
  const convListLoadingRef = useRef(false)
  const convListLoadingMoreRef = useRef(false)
  const convPagerRef = useRef<Pager | null>(null)
  const convListLoadMoreCooldownRef = useRef(0)

  useEffect(() => {
    convListLoadingRef.current = convListLoading
  }, [convListLoading])
  useEffect(() => {
    convListLoadingMoreRef.current = convListLoadingMore
  }, [convListLoadingMore])
  useEffect(() => {
    convPagerRef.current = convPager
  }, [convPager])

  useEffect(() => {
    messagesRef.current = messages
  }, [messages])
  useEffect(() => {
    conversationIdRef.current = conversationId
  }, [conversationId])
  useEffect(() => {
    messagesHasMoreRef.current = messagesHasMore
  }, [messagesHasMore])
  useEffect(() => {
    messagesLoadingOlderRef.current = messagesLoadingOlder
  }, [messagesLoadingOlder])
  useEffect(() => {
    convMessagesLoadingRef.current = convMessagesLoading
  }, [convMessagesLoading])
  useEffect(() => {
    runningRef.current = running
  }, [running])

  /** 进入「新对话」：清空当前会话与消息区；若有 Start 节点额外参数则弹出设置弹窗 */
  const enterNewChatMode = useCallback((targetApp: ReleasedApp) => {
    if (runningRef.current) return
    setConversationId('')
    setMessages([])
    setMessagesHasMore(false)
    prependScrollSnapRef.current = null
    setConvDetailError('')
    setExpandedLogMessageIds([])
    const fields = extractStartInputFields(targetApp)
    setStartFields(fields)
    if (fields.length > 0) {
      setStartParamsModalOpen(true)
    } else {
      setStartParamsModalOpen(false)
    }
  }, [])

  useLayoutEffect(() => {
    setConvPage(1)
  }, [appId])

  useLayoutEffect(() => {
    if (convRefreshTrigger === 0) return
    setConvPage(1)
  }, [convRefreshTrigger])

  useEffect(() => {
    if (!currentId || !appId) {
      setLoading(false)
      return
    }
    setLoading(true)
    setError('')
    setStartParamsModalOpen(false)
    workspaceApi.getReleasedApps(currentId)
      .then(({ data }) => {
        const list = data.data?.apps ?? []
        const target = list.find((item) => item.app_id === appId) ?? null
        if (!target) {
          setError('未找到该应用')
          setApp(null)
          setStartFields([])
          return
        }
        setApp(target)
        enterNewChatMode(target)
      })
      .catch((err) => {
        setError(getApiErrorMessage(err, '加载应用信息失败'))
        setStartFields([])
      })
      .finally(() => setLoading(false))
  }, [currentId, appId])

  useEffect(() => {
    if (!currentId || !appId || !app || app.app_id !== appId) {
      return
    }
    let cancelled = false
    const isFirstPage = convPage === 1
    if (isFirstPage) {
      setConvListLoading(true)
      setConvListError('')
    } else {
      setConvListLoadingMore(true)
    }
    workspaceApi
      .listPlazaConversations(currentId, appId, convPage, 15)
      .then(({ data }) => {
        if (cancelled) return
        const d = (data as ApiResponse<PlazaConversationsData>).data
        const rows = d?.conversations ?? []
        const pager = d?.pager ?? null
        setConvPager(pager)
        if (isFirstPage) {
          setConvList(rows)
        } else {
          setConvList((prev) => {
            const seen = new Set(prev.map((r) => r.id))
            const next = [...prev]
            for (const r of rows) {
              if (!seen.has(r.id)) {
                seen.add(r.id)
                next.push(r)
              }
            }
            return next
          })
        }
      })
      .catch((err) => {
        if (cancelled) return
        if (isFirstPage) {
          setConvListError(getApiErrorMessage(err, '加载会话列表失败'))
          setConvList([])
          setConvPager(null)
        } else {
          setConvPage((p) => Math.max(1, p - 1))
        }
      })
      .finally(() => {
        if (!cancelled) {
          if (isFirstPage) setConvListLoading(false)
          else setConvListLoadingMore(false)
        }
      })
    return () => {
      cancelled = true
    }
  }, [currentId, appId, app, convPage, convRefreshTrigger])

  const onConvListScroll = useCallback(() => {
    const el = convListScrollRef.current
    if (!el || convListLoadingRef.current || convListLoadingMoreRef.current) return
    const pager = convPagerRef.current
    if (!pager || pager.TotalPage < 1 || pager.CurrentPage >= pager.TotalPage) return
    if (el.scrollTop + el.clientHeight < el.scrollHeight - CONV_LIST_BOTTOM_THRESHOLD_PX) return
    const now = Date.now()
    if (now - convListLoadMoreCooldownRef.current < CONV_LIST_LOAD_MORE_COOLDOWN_MS) return
    convListLoadMoreCooldownRef.current = now
    setConvPage((p) => p + 1)
  }, [])

  useLayoutEffect(() => {
    const snap = prependScrollSnapRef.current
    const scrollEl = streamScrollRef.current
    if (snap && scrollEl) {
      scrollEl.scrollTop = scrollEl.scrollHeight - snap.height + snap.top
      prependScrollSnapRef.current = null
      return
    }
    if (convMessagesLoading) return
    streamBottomRef.current?.scrollIntoView({ behavior: 'auto' })
  }, [messages, convMessagesLoading])

  const appName = useMemo(() => app?.name?.trim() || app?.app_id || '应用', [app])

  const loadOlderPlazaMessages = useCallback(async () => {
    if (!currentId || !appId) return
    const convId = conversationIdRef.current
    if (!convId) return
    if (!messagesHasMoreRef.current || messagesLoadingOlderRef.current) return
    const oldestId = oldestPersistedMessageIdForBefore(messagesRef.current)
    if (!oldestId) return

    setMessagesLoadingOlder(true)
    const el = streamScrollRef.current
    if (el) {
      prependScrollSnapRef.current = { height: el.scrollHeight, top: el.scrollTop }
    }
    try {
      const { data } = await workspaceApi.getPlazaConversation(currentId, appId, convId, {
        before_id: oldestId,
        per_page: PLAZA_MESSAGES_PER_PAGE,
      })
      const payload = (data as ApiResponse<PlazaConversationDetailData>).data
      const rawMsgs = payload?.messages ?? []
      setMessagesHasMore(Boolean(payload?.has_more))
      const chunk = mapPlazaHistoryToChat(rawMsgs)
      if (chunk.length === 0) {
        prependScrollSnapRef.current = null
        setMessagesHasMore(false)
        return
      }
      setMessages((prev) => {
        const seen = new Set(prev.map((m) => m.id))
        const merged = chunk.filter((m) => !seen.has(m.id))
        return merged.length ? [...merged, ...prev] : prev
      })
    } catch {
      prependScrollSnapRef.current = null
    } finally {
      setMessagesLoadingOlder(false)
    }
  }, [currentId, appId])

  const onStreamScroll = useCallback(() => {
    if (convMessagesLoadingRef.current) return
    const el = streamScrollRef.current
    if (!el || el.scrollTop > STREAM_SCROLL_TOP_THRESHOLD_PX) return
    const now = Date.now()
    if (now - olderFetchCooldownRef.current < 500) return
    if (!messagesHasMoreRef.current || messagesLoadingOlderRef.current) return
    olderFetchCooldownRef.current = now
    void loadOlderPlazaMessages()
  }, [loadOlderPlazaMessages])

  const startNewChat = useCallback(() => {
    if (!app) return
    enterNewChatMode(app)
  }, [app, enterNewChatMode])

  const openConversation = useCallback(
    async (row: PlazaChatConversation) => {
      if (running || !currentId || !appId || !app) return
      setStartParamsModalOpen(false)
      setConvMessagesLoading(true)
      setConvDetailError('')
      prependScrollSnapRef.current = null
      try {
        const { data } = await workspaceApi.getPlazaConversation(currentId, appId, row.id, {
          per_page: PLAZA_MESSAGES_PER_PAGE,
        })
        const payload = (data as ApiResponse<PlazaConversationDetailData>).data
        const conv = payload?.conversation
        const rawMsgs = payload?.messages ?? []
        if (!conv?.id) {
          throw new Error('会话数据为空')
        }
        setConversationId(conv.id)
        setMessages(mapPlazaHistoryToChat(rawMsgs))
        setMessagesHasMore(Boolean(payload?.has_more))
        const base = extractStartInputFields(app)
        setStartFields(mergeStartFieldsFromSavedInputs(base, conv.inputs))
        setExpandedLogMessageIds([])
      } catch (err) {
        setConvDetailError(getApiErrorMessage(err, '加载会话失败'))
        setMessagesHasMore(false)
      } finally {
        setConvMessagesLoading(false)
      }
    },
    [running, currentId, appId, app],
  )

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault()
    const text = input.trim()
    if (!text || !currentId || !appId || running || convMessagesLoading) {
      return
    }

    setConvDetailError('')

    const nowIso = new Date().toISOString()
    const assistantId = `${Date.now()}-a`
    const userMsg: ChatMessage = {
      id: `${Date.now()}-u`,
      role: 'user',
      content: text,
      sentAt: nowIso,
    }
    const assistantMsg: ChatMessage = {
      id: assistantId,
      role: 'assistant',
      content: '',
      sentAt: nowIso,
      nodeEvents: [],
    }
    setMessages((prev) => [...prev, userMsg, assistantMsg])
    setInput('')
    setRunning(true)

    try {
      const extraInputs: Record<string, unknown> = {}
      for (const f of startFields) {
        extraInputs[f.name] = f.value
      }
      const response = await workspaceApi.runReleasedApp(currentId, appId, {
        query: text,
        conversation_id: conversationId || undefined,
        inputs: extraInputs,
      })
      if (!response.ok || !response.body) {
        throw new Error('运行失败')
      }
      const reader = response.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split('\n')
        buffer = lines.pop() ?? ''
        for (const line of lines) {
          const trimmed = line.trim()
          if (!trimmed.startsWith('data: ')) continue
          const payload = trimmed.slice(6)
          try {
            const obj = JSON.parse(payload)
            if (obj.event === 'node_started') {
              const d = obj.data as { node_id?: string; title?: string; node_type?: string } | undefined
              const nodeID = (d?.node_id || '').toString()
              const title = (d?.title || d?.node_type || '未知节点').toString()
              const nodeType = (d?.node_type || 'unknown').toString()
              setMessages((prev) =>
                prev.map((m) => {
                  if (m.id !== assistantId) return m
                  const events = m.nodeEvents ?? []
                  if (events.some((n) => n.node_id === nodeID)) return m
                  return {
                    ...m,
                    nodeEvents: [...events, { node_id: nodeID, node_type: nodeType, title, status: 'running' }],
                  }
                }),
              )
              continue
            }
            if (obj.event === 'message') {
              const answerChunk = typeof obj.answer === 'string' ? obj.answer : ''
              const outputChunk = typeof obj.output === 'string' ? obj.output : ''
              const chunk = answerChunk || outputChunk
              if (!chunk) continue
              setMessages((prev) =>
                prev.map((m) => (m.id === assistantId ? { ...m, content: `${m.content}${chunk}` } : m)),
              )
              continue
            }
            if (obj.event === 'node_finished' && obj.data) {
              const d = obj.data as {
                node_id?: string
                title?: string
                node_type?: string
                status?: string
                elapsed_time?: number
                error?: string
                outputs?: { conversation_id?: string }
              }
              const nodeID = (d.node_id || '').toString()
              const ok = d.status === 'succeeded'
              setMessages((prev) =>
                prev.map((m) => {
                  if (m.id !== assistantId) return m
                  return {
                    ...m,
                    nodeEvents: (m.nodeEvents ?? []).map((n) =>
                      n.node_id === nodeID
                        ? {
                            ...n,
                            status: ok ? 'succeeded' : 'failed',
                            elapsed_time: d.elapsed_time,
                            error: d.error || undefined,
                          }
                        : n,
                    ),
                  }
                }),
              )
              if (d.node_type === 'start' && typeof d.outputs?.conversation_id === 'string') {
                setConversationId(d.outputs.conversation_id)
              }
              continue
            }
            if (obj.error) {
              // ignore raw error message display, keep node status cards only
            }
          } catch {
            // ignore non-JSON payload
          }
        }
      }
      setMessages((prev) =>
        prev.map((m) => (m.id === assistantId ? { ...m, content: m.content || '（未返回内容）' } : m)),
      )
    } catch (err) {
      setMessages((prev) =>
        prev.map((m) =>
          m.id === assistantId
            ? {
                ...m,
                nodeEvents: [
                  ...(m.nodeEvents ?? []),
                  {
                    node_id: `${assistantId}-failed`,
                    node_type: 'workflow',
                    title: getApiErrorMessage(err, '运行失败'),
                    status: 'failed',
                  },
                ],
              }
            : m,
        ),
      )
    } finally {
      setRunning(false)
      setConvRefreshTrigger((n) => n + 1)
    }
  }

  if (!currentId) {
    return (
      <div className="page">
        <h1>广场对话</h1>
        <p className="text-muted">请先从左上角选择工作空间</p>
      </div>
    )
  }

  if (loading) {
    return (
      <div className="page">
        <h1>广场对话</h1>
        <p>加载中...</p>
      </div>
    )
  }

  if (error || !app) {
    return (
      <div className="page">
        <h1>广场对话</h1>
        <div className="error-msg">{error || '应用不存在'}</div>
        <p style={{ marginTop: '1rem' }}>
          <Link to="/plaza" className="back-link">返回广场</Link>
        </p>
      </div>
    )
  }

  return (
    <div className="page plaza-chat-page">
      <Link to="/plaza" className="back-link">← 返回广场</Link>
      <div className="plaza-chat-layout">
        <aside className="plaza-chat-sidebar" aria-label="广场会话列表">
          <button
            type="button"
            className="plaza-chat-sidebar__new-chat"
            disabled={running || convMessagesLoading}
            onClick={startNewChat}
          >
            <span className="plaza-chat-sidebar__new-chat-icon" aria-hidden="true">
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />
                <line x1="12" y1="8" x2="12" y2="14" />
                <line x1="9" y1="11" x2="15" y2="11" />
              </svg>
            </span>
            开始新对话
          </button>
          <div className="plaza-chat-sidebar__sep" role="separator" aria-hidden="true" />
          <div className="plaza-chat-sidebar__section-label">历史对话</div>
          {convListLoading && <p className="text-muted plaza-chat-sidebar__hint">加载中…</p>}
          {convListError && !convListLoading && <p className="error-msg plaza-chat-sidebar__hint">{convListError}</p>}
          <div
            ref={convListScrollRef}
            className="plaza-chat-conv-list-scroll"
            onScroll={onConvListScroll}
          >
            <ul className="plaza-chat-conv-list">
              {convList.map((row) => (
                <li key={row.id}>
                  <button
                    type="button"
                    className={`plaza-chat-conv-item ${conversationId === row.id ? 'plaza-chat-conv-item--active' : ''}`}
                    disabled={running || convMessagesLoading}
                    onClick={() => void openConversation(row)}
                  >
                    <span className="plaza-chat-conv-item__title">{conversationListTitle(row)}</span>
                  </button>
                </li>
              ))}
            </ul>
            {convListLoadingMore ? (
              <p className="text-muted plaza-chat-conv-list-status" role="status">
                加载更多…
              </p>
            ) : null}
            {convPager &&
            convPager.TotalPage > 0 &&
            convPager.CurrentPage >= convPager.TotalPage &&
            convList.length > 0 &&
            !convListLoading ? (
              <p className="text-muted plaza-chat-conv-list-status" aria-live="polite">
                已加载全部会话
              </p>
            ) : null}
          </div>
        </aside>
        <div className="plaza-chat-main">
      {convDetailError ? <div className="error-msg plaza-chat-main__alert">{convDetailError}</div> : null}
      <div className="plaza-chat-header">
        <h1>{appName}</h1>
      </div>
      <div className="plaza-chat-stream">
        <div
          ref={streamScrollRef}
          className="plaza-chat-stream__scroll"
          onScroll={onStreamScroll}
        >
        {messagesLoadingOlder ? (
          <div className="plaza-chat-stream__older text-muted" role="status">
            加载更早消息…
          </div>
        ) : null}
        {convMessagesLoading ? (
          <div className="plaza-chat-stream__loading text-muted" role="status">
            加载会话消息…
          </div>
        ) : null}
        {messages.map((msg, idx) => {
          const timeLabel = formatPlazaMessageTime(msg.sentAt)
          const dateKey = messageCalendarKey(msg.sentAt)
          const prevDateKey = idx > 0 ? messageCalendarKey(messages[idx - 1]?.sentAt) : ''
          const showDateDivider = idx > 0 && dateKey !== '' && prevDateKey !== '' && dateKey !== prevDateKey
          return (
          <Fragment key={msg.id}>
          {showDateDivider ? (
            <div className="plaza-chat-date-divider" role="separator" aria-label={`日期 ${formatPlazaDateDividerLabel(dateKey)}`}>
              <span className="plaza-chat-date-divider__line" aria-hidden="true" />
              <span className="plaza-chat-date-divider__label">{formatPlazaDateDividerLabel(dateKey)}</span>
              <span className="plaza-chat-date-divider__line" aria-hidden="true" />
            </div>
          ) : null}
          <div className={`plaza-chat-row ${msg.role === 'user' ? 'plaza-chat-row--user' : 'plaza-chat-row--assistant'}`}>
            <span className={`plaza-chat-avatar ${msg.role === 'user' ? 'plaza-chat-avatar--user' : 'plaza-chat-avatar--assistant'}`} aria-hidden="true">
              {msg.role === 'user' ? <UserAvatar /> : <AssistantAvatar />}
            </span>
            <div className="plaza-chat-bubble-wrap">
            <div className={`plaza-chat-bubble ${msg.role === 'user' ? 'plaza-chat-bubble--user' : 'plaza-chat-bubble--assistant'}`}>
              {msg.role === 'assistant' && (msg.nodeEvents?.length ?? 0) > 0 && (
                <div className="plaza-chat-run-card-compact">
                  <div className="plaza-chat-run-strip">
                  <div className="wf-run-logs-body plaza-chat-run-strip__body">
                    {(() => {
                      const expandedAll = expandedLogMessageIds.includes(msg.id)
                      return (expandedAll
                        ? (msg.nodeEvents ?? [])
                        : (msg.nodeEvents ?? []).slice(-1)
                      ).map((nd) => (
                        <div key={`${msg.id}-${nd.node_id}`} className={`wf-run-node-card wf-run-node-card--${nd.status}`}>
                          <div className="wf-run-node-header">
                            <span className={`wf-run-node-status wf-run-node-status--${nd.status}`}>
                              {nd.status === 'running' ? (
                                <svg className="wf-run-spin" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round">
                                  <path d="M21 12a9 9 0 1 1-6.219-8.56" />
                                </svg>
                              ) : nd.status === 'succeeded' ? (
                                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                                  <polyline points="20 6 9 17 4 12" />
                                </svg>
                              ) : (
                                <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                                  <line x1="18" y1="6" x2="6" y2="18" />
                                  <line x1="6" y1="6" x2="18" y2="18" />
                                </svg>
                              )}
                            </span>
                            <span className="wf-run-node-title">{nd.title}</span>
                            {nd.elapsed_time != null && (
                              <span className="wf-run-node-time">{nd.elapsed_time.toFixed(2)}s</span>
                            )}
                          </div>
                        </div>
                      ))
                    })()}
                  </div>
                  {(msg.nodeEvents?.length ?? 0) > 1 && (
                    <div
                      className="plaza-chat-run-strip__toggle"
                      role="button"
                      tabIndex={0}
                      onClick={() =>
                        setExpandedLogMessageIds((prev) =>
                          prev.includes(msg.id) ? prev.filter((id) => id !== msg.id) : [...prev, msg.id],
                        )
                      }
                      onKeyDown={(e) => {
                        if (e.key === 'Enter' || e.key === ' ') {
                          e.preventDefault()
                          setExpandedLogMessageIds((prev) =>
                            prev.includes(msg.id) ? prev.filter((id) => id !== msg.id) : [...prev, msg.id],
                          )
                        }
                      }}
                    >
                      <span className={`wf-run-node-chevron ${expandedLogMessageIds.includes(msg.id) ? 'wf-run-node-chevron--open' : ''}`}>
                        <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                          <polyline points="9 18 15 12 9 6" />
                        </svg>
                      </span>
                    </div>
                  )}
                </div>
                </div>
              )}
              {msg.role === 'assistant' ? <PlazaAssistantMessageBody content={msg.content} /> : msg.content}
            </div>
            {timeLabel ? (
              <time className="plaza-chat-msg-time" dateTime={msg.sentAt}>
                {timeLabel}
              </time>
            ) : null}
            </div>
          </div>
          </Fragment>
          )
        })}
        <div ref={streamBottomRef} aria-hidden="true" />
        </div>
        {startParamsModalOpen && startFields.length > 0 ? (
          <div
            className="plaza-start-modal-backdrop"
            role="presentation"
            onClick={() => setStartParamsModalOpen(false)}
          >
            <div
              className="plaza-start-card plaza-start-modal-card"
              role="dialog"
              aria-modal="true"
              aria-labelledby="plaza-start-params-title"
              onClick={(e) => e.stopPropagation()}
            >
              <h3 id="plaza-start-params-title">新对话参数</h3>
              <p className="text-muted plaza-start-modal-desc">以下参数会随每次提问一并提交给应用。</p>
              <div className="plaza-start-inputs__grid">
                {startFields.map((f, idx) => (
                  <div key={f.name} className="form-group">
                    <label>
                      {f.name} <span className="text-muted">({f.type})</span>
                    </label>
                    <input
                      type="text"
                      value={f.value}
                      placeholder={`输入 ${f.name}`}
                      onChange={(e) =>
                        setStartFields((prev) => prev.map((it, i) => (i === idx ? { ...it, value: e.target.value } : it)))
                      }
                    />
                  </div>
                ))}
              </div>
              <div className="plaza-start-card__actions plaza-start-card__actions--split">
                <button type="button" className="btn btn-secondary" onClick={() => setStartParamsModalOpen(false)}>
                  取消
                </button>
                <button type="button" className="btn btn-primary" onClick={() => setStartParamsModalOpen(false)}>
                  确定
                </button>
              </div>
            </div>
          </div>
        ) : null}
      </div>
      <div className="plaza-chat-footer">
        {startFields.length > 0 && (
          <button
            type="button"
            className="plaza-chat-params-bar"
            aria-label="修改新对话参数"
            onClick={() => setStartParamsModalOpen(true)}
          >
            <span className="plaza-chat-params-bar__icon" aria-hidden="true">
              <svg width="18" height="18" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <circle cx="12" cy="12" r="3" />
                <path d="M12 1v2M12 21v2M4.22 4.22l1.42 1.42M18.36 18.36l1.42 1.42M1 12h2M21 12h2M4.22 19.78l1.42-1.42M18.36 5.64l1.42-1.42" />
              </svg>
            </span>
            <span className="plaza-chat-params-bar__main">
              <span className="plaza-chat-params-bar__title">新对话参数</span>
            </span>
            <span className="plaza-chat-params-bar__action" aria-hidden="true">
              <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                <path d="M12 20h9" />
                <path d="M16.5 3.5a2.12 2.12 0 0 1 3 3L7 19l-4 1 1-4L16.5 3.5z" />
              </svg>
            </span>
          </button>
        )}
        <form className="plaza-chat-input-wrap" onSubmit={handleSubmit}>
          <input
            type="text"
            className="plaza-chat-input"
            placeholder="输入问题，回车发送"
            value={input}
            onChange={(e) => setInput(e.target.value)}
            disabled={running || convMessagesLoading}
          />
          <button
            type="submit"
            className="plaza-chat-send-btn"
            disabled={!input.trim() || running || convMessagesLoading}
            aria-label={running ? '生成中，请稍候' : '发送'}
            title={running ? '生成中…' : '发送'}
          >
            {running ? (
              <span className="plaza-chat-send-btn__spinner" aria-hidden />
            ) : (
              <svg
                className="plaza-chat-send-btn__icon"
                width="20"
                height="20"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                strokeWidth="2.25"
                strokeLinecap="round"
                strokeLinejoin="round"
                aria-hidden="true"
              >
                <path d="M22 2L11 13" />
                <path d="M22 2l-7 20-4-9-9-4 20-7z" />
              </svg>
            )}
          </button>
        </form>
      </div>
        </div>
      </div>
    </div>
  )
}
