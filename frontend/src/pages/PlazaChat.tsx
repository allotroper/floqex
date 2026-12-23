import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { Link, useParams } from 'react-router-dom'
import {
  ArrowDown, ArrowLeft, ArrowUp, Bot, ChevronRight, History, LoaderCircle, PanelLeftOpen,
  SlidersHorizontal, Sparkles, SquarePen, X,
} from 'lucide-react'
import { consumeWorkflowStream } from '@/api/workflow'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { workspaceApi, type PlazaChatConversation, type PlazaChatMessage, type ReleasedApp } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import PlazaChatHistory from './PlazaChatHistory'
import PlazaChatMessages, { type ChatMessage } from './PlazaChatMessages'
import { useHarnessRun } from './harness/useHarnessRun'
import { isActive, publicText } from './harness/runStream'
import RunProgress, { HistoricalRun } from './harness/RunProgress'
import PersonalSkills, { usePersonalSkills } from './harness/PersonalSkills'
import { useManualWorkflow } from './harness/ManualWorkflow'
import { useWorkflows } from './harness/WorkflowForm'
import TaskPolicy from './harness/TaskPolicy'
import './plaza-chat.css'

type StartInputField = {
  name: string
  type: string
  value: string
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

function mergeStartFieldsFromSavedInputs(base: StartInputField[], inputs: unknown): StartInputField[] {
  if (!inputs || typeof inputs !== 'object' || Array.isArray(inputs)) return base
  const obj = inputs as Record<string, unknown>
  return base.map((f) => {
    if (!Object.prototype.hasOwnProperty.call(obj, f.name)) return f
    const v = obj[f.name]
    return { ...f, value: v == null ? '' : String(v) }
  })
}

function mapPlazaHistoryToChat(rows: PlazaChatMessage[], conversation: string, harness: boolean): ChatMessage[] {
  if (rows.some(row => (row.conversation_id && row.conversation_id !== conversation) ||
    (harness && row.include_steps !== undefined && typeof row.include_steps !== 'boolean'))) throw new Error('会话不匹配')
  return rows.map((m) => ({
    runId: harness && typeof m.run_id === 'string' ? m.run_id : undefined,
    includeSteps: m.include_steps,
    id: m.id,
    role: m.role === 'assistant' ? 'assistant' : 'user',
    content: harness && m.role === 'assistant' ? publicText(m.content) : m.content ?? '',
    sentAt: m.created_at,
  }))
}

// Keep a single user/assistant pair while the authenticated history catches up.
// Only an explicitly public answer can become a chat bubble.
function withTurn(rows: ChatMessage[], runId: string, query: string, answer: string, includeSteps?: boolean, fromServer = false) {
  const next = [...rows]
  let user = next.findIndex(row => row.runId === runId && row.role === 'user')
  if (user < 0 && fromServer) {
    // Legacy messages had no run ID. Only associate an exact, trailing turn.
    const index = next.length - (next[next.length - 1]?.role === 'assistant' ? 2 : 1)
    const row = next[index]
    if (row?.role === 'user' && !row.runId && row.content === query &&
      (!next[index + 1] || next[index + 1].content === answer)) {
      next[index] = { ...row, runId, includeSteps }
      user = index
    } else if (answer && next.length) return rows
  }
  if (user < 0) {
    user = next.length
    next.push({ id: runId + '-user', role: 'user', content: query, runId, includeSteps })
  }
  const reply = next[user + 1]
  if (answer && !(reply?.role === 'assistant' && (reply.runId === runId || (!reply.runId && reply.content === answer)))) {
    next.splice(user + 1, 0, { id: runId + '-assistant', role: 'assistant', content: answer, runId })
  }
  return next
}

const PLAZA_MESSAGES_PER_PAGE = 30
const STREAM_SCROLL_TOP_THRESHOLD_PX = 72

function oldestPersistedMessageIdForBefore(msgs: ChatMessage[]): string {
  for (const m of msgs) {
    if (/^\d+$/.test(m.id)) return m.id
  }
  return ''
}

export default function PlazaChat() {
  const { currentId } = useWorkspace()
  const { appId = '' } = useParams()
  const { user } = useAuth()
  const [app, setApp] = useState<ReleasedApp | null>(null)
  const [error, setError] = useState('')
  const [retry, setRetry] = useState(0)

  useEffect(() => {
    if (!currentId || !appId) return
    let ignore = false
    setError('')
    setApp(null)
    workspaceApi.getReleasedApps(currentId)
      .then(({ data }) => {
        if (ignore) return
        const target = data.data?.apps?.find((item) => item.app_id === appId && item.workspace_id === currentId)
        if (!target) throw new Error('未找到该智能体，请确认它已发布。')
        setApp(target)
      })
      .catch((err) => {
        if (!ignore) setError(getApiErrorMessage(err, '加载智能体失败'))
      })
    return () => { ignore = true }
  }, [currentId, appId, retry])

  if (!currentId || !app || app.app_id !== appId || app.workspace_id !== currentId) {
    return (
      <div className="plaza-chat-state">
        {!currentId ? <p>请先选择工作空间</p> : error ? (
          <>
            <p role="alert">{error}</p>
            <button type="button" className="btn btn-secondary" onClick={() => setRetry(retry + 1)}>重新加载</button>
          </>
        ) : <p role="status">加载中…</p>}
        <Link to="/plaza"><ArrowLeft size={15} aria-hidden />返回广场</Link>
      </div>
    )
  }

  return (
    <ChatSession key={`${user?.id}:${currentId}:${appId}`} app={app} userName={user?.name?.trim() || ''} />
  )
}

function ChatSession({ app, userName }: { app: ReleasedApp; userName: string }) {
  const { app_id: appId, workspace_id: workspaceId } = app
  const appName = app.name?.trim() || '智能体'
  const [input, setInput] = useState('')
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const harness = (app.execution_mode ?? app.mode) === 'harness'
  const task = useHarnessRun(workspaceId, appId, harness ? 'plaza' : null)
  const [streaming, setRunning] = useState(false)
  const running = streaming || task.active || task.busy
  const runningRef = useRef(false)
  const [conversationId, setConversationId] = useState('')
  const personal = usePersonalSkills(workspaceId, appId, conversationId, harness)
  const menu = useWorkflows(workspaceId, appId, 'menu', harness)
  const workflow = useManualWorkflow(menu.items)
  const direct = workflow.choice?.mode === 'direct'
  const blocked = (personal.blocked && !direct) || (!!workflow.choice && !workflow.current)
  const slash = harness && /^\/[^\s/]*$/.test(input) ? input.slice(1) : undefined
  const [title, setTitle] = useState('')
  const [historyRevision, setHistoryRevision] = useState(0)
  const [collapsed, setCollapsed] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const narrow = useMemo(() => window.matchMedia('(max-width: 800px)'), [])
  const [mobile, setMobile] = useState(narrow.matches)
  const defaultFields = useMemo(() => extractStartInputFields(app), [app])
  const [fields, setFields] = useState(defaultFields)
  const [editing, setEditing] = useState<StartInputField[] | null>(defaultFields.length ? defaultFields : null)
  const [opening, setOpening] = useState(false)
  const [error, setError] = useState('')
  const [hasMore, setHasMore] = useState(false)
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [olderError, setOlderError] = useState('')
  const [away, setAway] = useState(false)
  const scrollRef = useRef<HTMLDivElement>(null)
  const listRef = useRef<HTMLElement>(null)
  const showMessages = !opening && (messages.length > 0 || task.active || !!task.run || !!task.error || !!task.submitting)
  const inputRef = useRef<HTMLTextAreaElement>(null)
  const followLatest = useRef(true)
  const prependSnap = useRef<{ height: number; top: number } | null>(null)
  const historyVersion = useRef(0)

  // Fetch the authenticated turn on reattach and after the final reply.
  const runId = task.run?.run_id
  const runConversation = task.run?.conversation_id
  const finished = task.run && !isActive(task.run)
  const runQuery = task.run?.query
  const includeSteps = task.run?.include_steps
  const preview = task.active && task.run?.stream && includeSteps === false ? publicText(task.run.answer) : ''
  const visibleMessages: ChatMessage[] = task.submitting ? [
    ...messages, { id: 'submitting', role: 'user', content: task.submitting }, { id: 'waiting', role: 'assistant', content: '' },
  ] : preview && runId && runQuery ? withTurn(messages, runId, runQuery, preview, includeSteps) : messages
  const finalAnswer = task.run?.status === 'succeeded' ? publicText(task.run.answer) : ''
  const deny = task.deny
  useEffect(() => {
    if (!runId || !runConversation || !runQuery) return
    let ignore = false
    setConversationId(runConversation)
    setHistoryRevision(n => n + 1)
    setMessages(prev => withTurn(prev, runId, runQuery, finalAnswer, includeSteps))
    workspaceApi.getPlazaConversation(workspaceId, appId, runConversation, { per_page: PLAZA_MESSAGES_PER_PAGE })
      .then(({ data }) => {
        if (ignore) return
        const conversation = data.data?.conversation
        if (conversation?.id !== runConversation || (conversation.workspace_id && conversation.workspace_id !== workspaceId) ||
          (conversation.app_id && conversation.app_id !== appId)) return deny()
        const rows = mapPlazaHistoryToChat(data.data.messages ?? [], runConversation, true)
        setTitle(conversation.title || runQuery)
        // History can commit slightly ahead of the terminal stream frame.
        const visible = finished ? rows : rows.filter(m => m.runId !== runId || m.role === 'user')
        const turn = withTurn(visible, runId, runQuery, finalAnswer, includeSteps, true)
        setMessages(previous => {
          const first = previous.findIndex(m => m.id === turn[0]?.id)
          return first > 0 ? [...previous.slice(0, first), ...turn] : turn
        })
        setHasMore(Boolean(data.data.has_more))
        setError('')
      })
      .catch((err) => {
        if (ignore) return
        if ([401, 403, 404].includes(harnessFailure(err))) return deny()
        setError('暂时无法同步历史消息，请稍后重新打开此对话。')
      })
    return () => { ignore = true }
  }, [workspaceId, appId, runId, runConversation, finished, runQuery, finalAnswer, includeSteps, deny])

  useEffect(() => {
    const resize = () => {
      setMobile(narrow.matches)
      setDrawer(false)
    }
    narrow.addEventListener('change', resize)
    return () => narrow.removeEventListener('change', resize)
  }, [narrow])

  useLayoutEffect(() => {
    const field = inputRef.current
    if (!field) return
    field.style.height = 'auto'
    field.style.height = `${field.scrollHeight}px`
  }, [input])

  function goToLatest() {
    const el = scrollRef.current
    if (el) el.scrollTop = el.scrollHeight
    followLatest.current = true
    setAway(false)
  }

  useLayoutEffect(() => {
    const el = scrollRef.current
    if (!el || opening) return
    if (prependSnap.current) {
      const { height, top } = prependSnap.current
      el.scrollTop = el.scrollHeight - height + top
      prependSnap.current = null
    } else if (followLatest.current) {
      goToLatest()
    }
  }, [messages, opening, task.run, task.submitting])

  // 图片加载、输入框增高或窗口缩放时，仅在用户正阅读最新消息时跟随底部。
  useLayoutEffect(() => {
    const scroll = scrollRef.current
    const list = listRef.current
    if (!showMessages || !scroll || !list) return
    const observer = new ResizeObserver(() => {
      if (followLatest.current) scroll.scrollTop = scroll.scrollHeight
    })
    observer.observe(scroll)
    observer.observe(list)
    return () => observer.disconnect()
  }, [showMessages])

  function resetHistoryLoad() {
    if (harness) { task.clear(); personal.reset(); workflow.reset(); menu.retry() }
    historyVersion.current++
    prependSnap.current = null
    setLoadingOlder(false)
    setOlderError('')
    setError('')
    setDrawer(false)
    followLatest.current = true
    setAway(false)
  }

  function newChat() {
    if (running || opening) return
    resetHistoryLoad()
    setConversationId('')
    setTitle('')
    setMessages([])
    setHasMore(false)
    setInput('')
    setFields(defaultFields)
    if (defaultFields.length) setEditing(defaultFields)
    else inputRef.current?.focus()
  }

  async function openConversation(row: PlazaChatConversation) {
    if (running || opening) return
    resetHistoryLoad()
    setOpening(true)
    try {
      const { data } = await workspaceApi.getPlazaConversation(workspaceId, appId, row.id, {
        per_page: PLAZA_MESSAGES_PER_PAGE,
      })
      const payload = data.data
      const conv = payload?.conversation
      if (!conv || conv.id !== row.id || (conv.workspace_id && conv.workspace_id !== workspaceId) ||
        (conv.app_id && conv.app_id !== appId)) throw new Error('无法读取该会话')
      const rows = mapPlazaHistoryToChat(payload.messages ?? [], row.id, harness)
      setConversationId(conv.id)
      setTitle(conv.title?.trim() || '未命名会话')
      setInput('')
      setMessages(rows)
      setHasMore(Boolean(payload.has_more))
      setFields(mergeStartFieldsFromSavedInputs(defaultFields, conv.inputs))
    } catch (err) {
      setError(getApiErrorMessage(err, '加载会话失败'))
    } finally {
      setOpening(false)
    }
  }

  async function loadOlder() {
    const oldestId = oldestPersistedMessageIdForBefore(messages)
    if (!conversationId || !oldestId || !hasMore || opening || loadingOlder) return
    const version = historyVersion.current
    setLoadingOlder(true)
    setOlderError('')
    try {
      const { data } = await workspaceApi.getPlazaConversation(workspaceId, appId, conversationId, {
        before_id: oldestId,
        per_page: PLAZA_MESSAGES_PER_PAGE,
      })
      // 切换会话后，旧页不能再插到新对话前面。
      if (version !== historyVersion.current) return
      if (data.data?.conversation?.id !== conversationId) throw new Error('无法读取历史消息')
      const seen = new Set(messages.map((m) => m.id))
      const older = mapPlazaHistoryToChat(data.data.messages ?? [], conversationId, harness).filter((m) => !seen.has(m.id))
      setHasMore(!!data.data.has_more && older.length > 0)
      if (!older.length) return
      const el = scrollRef.current
      if (el) {
        followLatest.current = false
        prependSnap.current = { height: el.scrollHeight, top: el.scrollTop }
      }
      setMessages((prev) => [...older, ...prev])
    } catch (err) {
      if (version === historyVersion.current) setOlderError(getApiErrorMessage(err, '加载更早消息失败'))
    } finally {
      if (version === historyVersion.current) setLoadingOlder(false)
    }
  }

  function onScroll() {
    const el = scrollRef.current
    if (!el || opening) return
    const nearBottom = el.scrollHeight - el.clientHeight - el.scrollTop < 64
    followLatest.current = nearBottom
    setAway(!nearBottom)
    if (!nearBottom && !olderError && el.scrollTop < STREAM_SCROLL_TOP_THRESHOLD_PX) void loadOlder()
  }

  async function send() {
    const text = input.trim()
    if (!text || runningRef.current || running || opening) return
    if (harness) {
      setError('')
      followLatest.current = true
      if (slash != null || blocked) return
      await task.submit(text, {
        conversation: conversationId, workflow: workflow.choice,
        skills: direct ? { skip_personal_skills: true } : personal.choices,
        onConflict: () => { personal.reload(); menu.retry() },
        onAccepted: () => { setInput(''); personal.reset(); workflow.reset() },
      })
      return
    }
    runningRef.current = true
    setRunning(true)
    setError('')
    followLatest.current = true
    if (!conversationId) setTitle(text)
    const sentAt = new Date().toISOString()
    const assistantId = `${Date.now()}-a`
    setMessages((prev) => [
      ...prev,
      { id: `${Date.now()}-u`, role: 'user', content: text, sentAt },
      { id: assistantId, role: 'assistant', content: '', sentAt },
    ])
    setInput('')

    function updateReply(update: (msg: ChatMessage) => ChatMessage) {
      setMessages((prev) => prev.map((msg) => msg.id === assistantId ? update(msg) : msg))
    }

    try {
      const response = await workspaceApi.runReleasedApp(workspaceId, appId, {
        query: text,
        conversation_id: conversationId || undefined,
        inputs: Object.fromEntries(fields.map((field) => [field.name, field.value])),
      })
      const result = await consumeWorkflowStream(response, {
        onConversation: setConversationId,
        onNodes: (nodes) => {
          const nodeEvents = nodes.map(({ node_id, node_type, title, status, elapsed_time }) =>
            ({ node_id, node_type, title, status, elapsed_time }),
          )
          updateReply((msg) => ({ ...msg, nodeEvents }))
        },
        onMessage: (chunk) => updateReply((msg) => ({ ...msg, content: msg.content + chunk })),
      })
      updateReply((msg) => result.status === 'succeeded'
        ? { ...msg, content: msg.content || '（未返回内容）' }
        : { ...msg, runError: result.message })
    } catch {
      updateReply((msg) => ({ ...msg, runError: '无法连接工作流服务，请重试' }))
    } finally {
      runningRef.current = false
      setRunning(false)
      setHistoryRevision((n) => n + 1)
    }
  }

  if (task.denied) return (
    <div className="plaza-chat-state"><p role="alert">{task.error}</p>
      <Link to="/plaza"><ArrowLeft size={15} />返回广场</Link></div>
  )

  const history = (
    <PlazaChatHistory
      key={historyRevision}
      workspaceId={workspaceId}
      appId={appId}
      conversationId={conversationId}
      disabled={running || opening}
      drawer={mobile}
      onHide={() => mobile ? setDrawer(false) : setCollapsed(true)}
      onNew={newChat}
      onOpen={(row) => void openConversation(row)}
    />
  )

  return (
    <div className="plaza-chat-page">
      {mobile ? (
        <ChatDialog label="历史对话" className="plaza-drawer" open={drawer} onDismiss={() => setDrawer(false)}>
          {history}
        </ChatDialog>
      ) : <div hidden={collapsed} className="plaza-rail">{history}</div>}
      <div className="plaza-chat-main">
        <header className="plaza-chat-header">
          {(mobile || collapsed) && (
            <button className="plaza-icon-btn" type="button" title="历史对话" aria-label="展开历史对话"
              onClick={() => mobile ? setDrawer(true) : setCollapsed(false)}>
              {mobile ? <History size={20} aria-hidden /> : <PanelLeftOpen size={18} aria-hidden />}
            </button>
          )}
          <span className="plaza-agent-mark" aria-hidden><Bot size={19} /></span>
          <h1 title={appName}>{appName}</h1>
          {title && (
            <span className="plaza-topic"><ChevronRight size={14} aria-hidden /><span title={title}>{title}</span></span>
          )}
          <div className="plaza-tools">
            {harness && <TaskPolicy task={task} />}
            {fields.length > 0 && (
              <button type="button" className="plaza-icon-btn" onClick={() => setEditing(fields)}
                disabled={opening || running} aria-label="对话参数" title="对话参数" aria-haspopup="dialog">
                <SlidersHorizontal size={16} aria-hidden /><span>对话参数</span>
              </button>
            )}
            {(mobile || collapsed) && (
              <button type="button" className="plaza-icon-btn" onClick={newChat} aria-label="开始新对话"
                title="开始新对话" disabled={opening || running}>
                <SquarePen size={18} aria-hidden />
              </button>
            )}
          </div>
        </header>
        {error && <div role="alert" className="plaza-chat-error">{error}</div>}
        <div className="plaza-chat-stream" ref={scrollRef} onScroll={onScroll}>
          {opening ? (
            <div className="plaza-welcome" role="status"><LoaderCircle className="plaza-spin" />加载会话消息…</div>
          ) : !showMessages ? (
            <div className="plaza-welcome">
              <span className="plaza-welcome-icon"><Sparkles size={32} strokeWidth={1.7} aria-hidden /></span>
              <h2>{conversationId ? '暂无消息' : userName ? `你好，${userName}` : '你好'}</h2>
              <p>{app.description?.trim() || `有什么想问「${appName}」的？`}</p>
            </div>
          ) : (
            <section className="plaza-messages" ref={listRef} aria-label="对话消息">
              {hasMore && (
                <button type="button" className="plaza-load-more" disabled={loadingOlder} onClick={() => void loadOlder()}>
                  {loadingOlder ? '加载更早消息…' : olderError ? '加载失败，点击重试' : '查看更早消息'}
                </button>
              )}
              <PlazaChatMessages messages={visibleMessages} userName={userName || '我'} appName={appName}
                running={streaming || !!task.submitting || !!preview}
                renderRun={(id, steps) => id === runId && conversationId === runConversation
                  ? <RunProgress task={task} />
                  : steps === false ? null : <HistoricalRun key={conversationId + ':' + id} workspace={workspaceId} app={appId}
                    conversation={conversationId} id={id} />} />
              {harness && !task.run && <RunProgress task={task} />}
            </section>
          )}
        </div>
        <footer className="plaza-chat-footer">
          {away && (
            <button className="plaza-latest" type="button" aria-label="回到最新消息" title="回到最新消息" onClick={goToLatest}>
              <ArrowDown size={18} aria-hidden />
            </button>
          )}
          {harness && <PersonalSkills key={conversationId} state={personal} disabled={running || opening}
            workflow={workflow} workflowError={menu.error} retryWorkflows={menu.retry}
            slash={slash} clearSlash={() => { setInput(''); inputRef.current?.focus() }} />}
          <form className="plaza-composer" onSubmit={(event) => { event.preventDefault(); void send() }}>
            <textarea
              ref={inputRef}
              rows={1}
              className="plaza-chat-input"
              aria-label="输入消息"
              placeholder={!harness ? '输入消息…' : menu.items.length ? '输入消息，或输入 / 选择工作流或技能' : '输入消息，或输入 / 选择技能'}
              value={task.submitting ? '' : input}
              onChange={(event) => setInput(event.target.value)}
              onKeyDown={(event) => {
                if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
                event.preventDefault()
                if (!event.repeat) void send()
              }}
              disabled={opening}
              readOnly={running}
            />
            <button type="submit" className="plaza-send" disabled={!input.trim() || running || opening || slash != null || blocked}
              aria-label={running ? '生成中' : '发送'} title={running ? '生成中…' : '发送'}>
              {running ? <LoaderCircle size={18} className="plaza-spin" aria-hidden /> : <ArrowUp size={21} aria-hidden />}
            </button>
          </form>
          <div className="plaza-shortcuts">Enter 发送<span>Shift + Enter 换行</span></div>
        </footer>
      </div>
      {editing && (
        <ChatDialog label="对话参数" className="plaza-params" open onDismiss={() => setEditing(null)}>
          <form onSubmit={(event) => {
            event.preventDefault()
            setFields(editing)
            setEditing(null)
          }}>
            <header>
              <h2>对话参数</h2>
              <button type="button" className="plaza-icon-btn" aria-label="关闭" onClick={() => setEditing(null)}>
                <X size={18} aria-hidden />
              </button>
            </header>
            <p>这些参数会随当前对话的每次提问一起发送。</p>
            <div className="plaza-fields">
              {editing.map((field, index) => (
                <div key={field.name} className="form-group">
                  <label htmlFor={`plaza-field-${index}`}>{field.name} <span>({field.type})</span></label>
                  <input id={`plaza-field-${index}`} type="text" value={field.value} placeholder={`输入 ${field.name}`}
                    onChange={(event) => setEditing(editing.map((item, i) =>
                      i === index ? { ...item, value: event.target.value } : item))} />
                </div>
              ))}
            </div>
            <footer>
              <button type="button" className="btn btn-secondary" onClick={() => setEditing(null)}>取消</button>
              <button type="submit" className="btn btn-primary">确定</button>
            </footer>
          </form>
        </ChatDialog>
      )}
    </div>
  )
}

function ChatDialog({ label, className, open, onDismiss, children }: {
  label: string
  className: string
  open: boolean
  onDismiss: () => void
  children: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    if (!open) return
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [open])

  return (
    <dialog ref={ref} className={`plaza-dialog ${className}`} aria-label={label}
      onCancel={onDismiss} onClick={(event) => { if (event.target === event.currentTarget) onDismiss() }}>
      {children}
    </dialog>
  )
}
