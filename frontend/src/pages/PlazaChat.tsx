import { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import {
  ArrowDown, ArrowUp, Bot, ChevronDown, History, LoaderCircle, PanelLeftOpen, RefreshCw,
  SlidersHorizontal, SquarePen, Workflow, X,
} from 'lucide-react'
import Select from '@/components/Select'
import ChatAttachments, { useAttachmentDraft } from '@/components/ChatAttachments'
import { attachmentTitle, defaultFileLimits, fileHint, isImageFile, validFileLimits,
  imageFormats, imageHint, maxAttachments, validAttachments, type AttachmentRef, type ChatAttachment } from '@/api/chatAttachments'
import { consumeWorkflowStream, isFileInputType, missingAttachmentInput, workflowAttachmentCapabilities, workflowFileInputs, type WorkflowGraph } from '@/api/workflow'
import { workspaceApi, type PlazaChatConversation, type PlazaChatMessage, type ReleasedApp } from '@/api/workspace'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import { agentModeLabel } from '@/utils/agentModeLabels'
import { formatTimeAgoLabel } from '@/utils/time'
import { plazaFileAccess, plazaMode, type SessionState } from './plazaDirectory'
import PlazaDialog from './PlazaDialog'
import PlazaComposerMenu, { isFileShortcut } from './PlazaComposerMenu'
import PlazaChatHistory, { DirectoryHistory, RecentConversations, usePlazaHistory } from './PlazaChatHistory'
import PlazaChatMessages, { type ChatMessage } from './PlazaChatMessages'
import { useHarnessRun } from './harness/useHarnessRun'
import { isActive, plazaReplyPreview, publicText } from './harness/runStream'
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
  required: boolean
}

function workflowGraph(app: ReleasedApp | null) {
  const cfg = app?.override_configs as { workflow?: { graph?: WorkflowGraph } } | undefined
  return cfg?.workflow?.graph
}

function extractStartInputFields(app: ReleasedApp | null): StartInputField[] {
  const nodes = workflowGraph(app)?.nodes ?? []
  const startNode = nodes.find((n) => n?.slug === 'start')
  const fields = startNode?.inputs?.data ?? []
  return fields
    .filter((f) => !!f?.name && f.name !== 'text' && f.name !== 'conversation_id' && !isFileInputType(f.type))
    .map((f) => ({
      name: String(f.name),
      type: String(f.type ?? 'string'),
      value: f.value == null ? '' : String(f.value),
      required: f.required === true,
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

export function mapPlazaHistoryToChat(rows: PlazaChatMessage[], conversation: string, harness: boolean): ChatMessage[] {
  if (rows.some(row => (row.conversation_id && row.conversation_id !== conversation) ||
    !validAttachments(row.attachments) || (harness && row.include_steps !== undefined && typeof row.include_steps !== 'boolean'))) throw new Error('会话不匹配')
  return rows.map((m) => ({
    runId: harness && typeof m.run_id === 'string' ? m.run_id : undefined,
    includeSteps: m.include_steps,
    attachments: m.role === 'user' ? m.attachments : undefined,
    id: m.id,
    role: m.role === 'assistant' ? 'assistant' : 'user',
    content: harness && m.role === 'assistant' ? publicText(m.content) : m.content ?? '',
    sentAt: m.created_at,
  }))
}

// Keep a single user/assistant pair while the authenticated history catches up.
export function withTurn(rows: ChatMessage[], runId: string, query: string, answer: string, includeSteps?: boolean,
  source: 'run' | 'history' | 'step' = 'run', attachments?: ChatAttachment[]) {
  const next = [...rows]
  let user = next.findIndex(row => row.runId === runId && row.role === 'user')
  if (user < 0 && source === 'history') {
    // Legacy messages had no run ID. Only associate an exact, trailing turn.
    const index = next.length - (next[next.length - 1]?.role === 'assistant' ? 2 : 1)
    const row = next[index]
    if (query && !attachments?.length && !row?.attachments?.length && row?.role === 'user' && !row.runId && row.content === query &&
      (!next[index + 1] || next[index + 1].content === answer)) {
      next[index] = { ...row, runId, includeSteps }
      user = index
    } else if (answer && next.length && !attachments?.length) return rows
  }
  if (user < 0) {
    user = next.length
    next.push({ id: runId + '-user', role: 'user', content: query, runId, includeSteps, attachments })
  }
  const reply = next[user + 1]
  if (answer && !(reply?.role === 'assistant' && (reply.runId === runId || (!reply.runId && reply.content === answer)))) {
    next.splice(user + 1, 0, { id: runId + '-assistant', role: 'assistant', content: answer, runId, stepPreview: source === 'step' })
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

interface Props {
  app: ReleasedApp
  userName: string
  active: boolean
  refresh: () => void
  refreshing: boolean
  refreshError: string
  refreshVersion: number
  mobile: boolean
  collapsed: boolean
  historyTarget: HTMLDivElement | null
  onShowDirectory: () => void
  onHideDirectory: () => void
  report: (id: string, state: SessionState | undefined, active: boolean) => void
}

export default function PlazaChat({
  app, userName, active, mobile, collapsed, refresh, refreshing, refreshVersion, refreshError, historyTarget, onShowDirectory, onHideDirectory, report,
}: Props) {
  const { app_id: appId, workspace_id: workspaceId } = app
  const appName = app.name?.trim() || '智能体'
  const [input, setInput] = useState('')
  const [messages, setMessages] = useState<ChatMessage[]>([])
  const mode = plazaMode(app)
  const harness = mode === 'harness'
  const Icon = harness ? Bot : Workflow
  const task = useHarnessRun(workspaceId, appId, harness ? 'plaza' : null)
  const [streaming, setRunning] = useState(false)
  const runningRef = useRef(false)
  const [conversationId, setConversationId] = useState('')
  const personal = usePersonalSkills(workspaceId, appId, conversationId, harness && active)
  const menu = useWorkflows(workspaceId, appId, 'menu', harness && active, refreshVersion)
  const workflow = useManualWorkflow(menu.items)
  const direct = workflow.choice?.mode === 'direct'
  const access = plazaFileAccess(app, workflow.choice, workflow.current, menu.items)
  const advertisedLimits = workflow.current?.file_limits ?? app.file_limits
  const fileLimits = access.file ? undefined : validFileLimits(advertisedLimits) ? advertisedLimits : defaultFileLimits
  const max = fileLimits?.max_files ?? maxAttachments
  const attachments = useAttachmentDraft(workspaceId, appId, 'plaza', !task.denied, active, fileLimits)
  const running = streaming || task.active || task.busy || attachments.uploading
  const fileInput = useRef<HTMLInputElement>(null)
  const [fileNotice, setFileNotice] = useState<'all' | 'image' | 'file'>()
  const graph = useMemo(() => harness ? undefined : workflowGraph(app), [app, harness])
  const fileInputs = useMemo(() => graph ? workflowFileInputs(graph) : [], [graph])
  const fileChoices = useMemo(() => !graph ? [] : fileInputs.filter(field => {
    const capabilities = workflowAttachmentCapabilities(graph, field.name)
    return capabilities.images && !access.image || capabilities.files && !access.file
  }), [access.file, access.image, fileInputs, graph])
  const [selectedFileField, setSelectedFileField] = useState('')
  const fileField = fileChoices.find(field => field.name === selectedFileField) ?? fileChoices[0]
  const fieldCount = fileField ? attachments.rows.filter(row => row.field === fileField.name).length : attachments.rows.length
  const singleFile = fileField?.type === 'file'
  const pickerCount = singleFile ? fieldCount : attachments.rows.length
  const pickerMax = singleFile ? 1 : max
  const kind = (file: File) => isImageFile(file) ? 'image' : 'file'
  function unavailable(type: 'image' | 'file', field?: string) {
    if (access[type] || !graph || !fileInputs.length) return access[type]
    const capabilities = workflowAttachmentCapabilities(graph, field)
    const allowed = fileInputs.some(input => input.name === field) &&
      (type === 'image' ? capabilities.images : capabilities.files)
    return allowed ? '' : '所选参数没有启用此类附件，请检查文件读取节点。'
  }
  const imageReason = unavailable('image', fileField?.name)
  const fileKindReason = unavailable('file', fileField?.name)
  const pickerUnavailable = access.all || (imageReason && fileKindReason ? fileKindReason : '')
  const acceptedTypes = fileKindReason ? imageFormats.join(',') : undefined
  const pickerHint = pickerUnavailable || (fileKindReason ? imageHint : fileHint(fileLimits))
  const mismatch = attachments.rows.find(row =>
    unavailable(kind(row.file), row.field) || (!fileInputs.length && !!row.field) ||
    fileInputs.some(field => field.name === row.field && field.type === 'file' &&
      attachments.rows.filter(item => item.field === row.field).length > 1))
  const fileReason = mismatch ? unavailable(kind(mismatch.file), mismatch.field) || '请移除不符合当前参数配置的附件。'
    : fileNotice === 'all' ? pickerUnavailable : fileNotice === 'image' ? imageReason : fileNotice === 'file' ? fileKindReason : ''
  const canSend = !!input.trim() || attachments.rows.length > 0
  const slash = harness && /^\/[^\s/]*$/.test(input) ? input.slice(1) : undefined
  const [title, setTitle] = useState('')
  const [historyRevision, setHistoryRevision] = useState(0)
  const history = usePlazaHistory(workspaceId, appId, historyRevision, active && !task.denied)
  const [drawer, setDrawer] = useState(false)
  const defaultFields = useMemo(() => extractStartInputFields(app), [app])
  const [fields, setFields] = useState(defaultFields)
  const missingField = !harness && attachments.rows.length > 0 && missingAttachmentInput(fields)
  const blocked = attachments.blocked || !!mismatch || !!missingField || (personal.blocked && !direct) || (!!workflow.choice && !workflow.current)
  const [editing, setEditing] = useState<StartInputField[] | null>(null)
  const release = `${app.id}:${app.last_release_at ?? ''}`
  const fieldRelease = useRef(release)
  useLayoutEffect(() => {
    if (fieldRelease.current === release) return
    fieldRelease.current = release
    setFields(defaultFields)
    setEditing(null)
  }, [release, defaultFields])
  const [opening, setOpening] = useState(false)
  const [error, setError] = useState('')
  const [hasMore, setHasMore] = useState(false)
  const [loadingOlder, setLoadingOlder] = useState(false)
  const [olderError, setOlderError] = useState('')
  const [away, setAway] = useState(false)
  const stream = useRef<AbortController>()
  const scrollRef = useRef<HTMLDivElement>(null)
  const savedScroll = useRef(0)
  const listRef = useRef<HTMLElement>(null)
  const submitting = task.submitting !== undefined
  const showMessages = !opening && (messages.length > 0 || task.active || !!task.run || !!task.error || submitting)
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
  const runImages = task.run?.attachments
  const preview = task.active && !submitting ? plazaReplyPreview(task.run) : undefined
  const finalAnswer = task.run?.status === 'succeeded' ? publicText(task.run.answer) : ''
  // 预览只用于本次渲染，步骤变化时自动撤回，不写入消息或触发历史同步。
  const visibleMessages: ChatMessage[] = submitting ? [
    ...messages, { id: 'submitting', role: 'user', content: task.submitting ?? '', attachments: attachments.receipts }, { id: 'waiting', role: 'assistant', content: '' },
  ] : preview && runId && runQuery !== undefined
    ? withTurn(messages, runId, runQuery, preview.text, includeSteps, preview.position !== undefined ? 'step' : 'run', runImages)
    : messages
  useLayoutEffect(() => {
    if (!runId || !runConversation || runQuery === undefined) return
    setConversationId(runConversation)
    setMessages(prev => withTurn(prev, runId, runQuery, finalAnswer, includeSteps, 'run', runImages))
  }, [runId, runConversation, runQuery, finalAnswer, includeSteps, runImages])

  const deny = task.deny
  useEffect(() => {
    if (!runId || !runConversation || runQuery === undefined) return
    let ignore = false
    setHistoryRevision(n => n + 1)
    workspaceApi.getPlazaConversation(workspaceId, appId, runConversation, { per_page: PLAZA_MESSAGES_PER_PAGE })
      .then(({ data }) => {
        if (ignore) return
        const conversation = data.data?.conversation
        if (conversation?.id !== runConversation || (conversation.workspace_id && conversation.workspace_id !== workspaceId) ||
          (conversation.app_id && conversation.app_id !== appId)) return deny()
        const rows = mapPlazaHistoryToChat(data.data.messages ?? [], runConversation, true)
        setTitle(conversation.title || runQuery || attachmentTitle(runImages))
        // History can commit slightly ahead of the terminal stream frame.
        const visible = finished ? rows : rows.filter(m => m.runId !== runId || m.role === 'user')
        const turn = withTurn(visible, runId, runQuery, finalAnswer, includeSteps, 'history', runImages)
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
  }, [workspaceId, appId, runId, runConversation, finished, runQuery, finalAnswer, includeSteps, runImages, deny])

  const hasOptions = workflow.choice || task.policy || personal.hasChanges ||
    fields.some((field, i) => field.value !== defaultFields[i]?.value)
  const status = task.run?.status
  let state: SessionState | undefined
  if (status === 'waiting_approval') state = 'approval'
  else if (status === 'paused') state = 'paused'
  else if (running) state = 'running'
  else if (error || task.error || messages[messages.length - 1]?.runError || (finished && status !== 'succeeded')) state = 'attention'
  else if (input.trim() || attachments.rows.length) state = 'draft'
  else if (opening || conversationId || showMessages) state = 'conversation'
  else if (hasOptions) state = 'draft'

  useLayoutEffect(() => { report(appId, task.denied ? undefined : state, active) }, [appId, state, task.denied, active, report])
  useEffect(() => () => stream.current?.abort(), [])
  useLayoutEffect(() => {
    if (!active) {
      setDrawer(false)
      setEditing(null)
      return
    }
    const el = scrollRef.current
    if (el && !followLatest.current) el.scrollTop = savedScroll.current
    if (!mobile) inputRef.current?.focus({ preventScroll: true })
  }, [active, mobile])

  useLayoutEffect(() => {
    const field = inputRef.current
    if (!field) return
    field.style.height = 'auto'
    field.style.height = `${field.scrollHeight}px`
  }, [input, active, opening])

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
  }, [messages, opening, task.run, task.submitting, active])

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
  }, [showMessages, active])

  function resetHistoryLoad() {
    attachments.reset()
    setFileNotice(undefined)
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
    inputRef.current?.focus()
  }

  async function openConversation(row: PlazaChatConversation) {
    if (running || opening) return
    if (row.id === conversationId) { setDrawer(false); return }
    // A failed history request must leave the current text and files together.
    setDrawer(false)
    setError('')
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
      resetHistoryLoad()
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
      const conv = data.data?.conversation
      if (conv?.id !== conversationId || (conv.workspace_id && conv.workspace_id !== workspaceId) ||
        (conv.app_id && conv.app_id !== appId)) throw new Error('无法读取历史消息')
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
    savedScroll.current = el.scrollTop
    const nearBottom = el.scrollHeight - el.clientHeight - el.scrollTop < 64
    followLatest.current = nearBottom
    setAway(!nearBottom)
    if (!nearBottom && !olderError && el.scrollTop < STREAM_SCROLL_TOP_THRESHOLD_PX) void loadOlder()
  }

  function pickFiles() {
    if (running || opening || !active || attachments.rows.length >= max || pickerCount >= pickerMax) return
    if (pickerUnavailable) setFileNotice('all')
    else fileInput.current?.click()
  }

  function selectFiles(files: File[]) {
    if (running || opening || !active || !files.length) return
    if (pickerUnavailable) {
      setFileNotice('all')
      return
    }
    const disallowed = files.find(file => unavailable(kind(file), fileField?.name))
    if (disallowed) {
      setFileNotice(kind(disallowed))
      return
    }
    setFileNotice(undefined)
    void attachments.append(files, fileField?.name, singleFile)
  }

  async function send() {
    const text = input.trim()
    if (!active || !canSend || blocked || runningRef.current || running || opening || slash != null || task.denied) return
    runningRef.current = true
    setFileNotice(undefined)
    setError('')
    try {
      const prepared = await attachments.prepare()
      if (!prepared) return
      followLatest.current = true
      if (!harness) {
        await sendWorkflow(text, prepared.receipts, prepared.refs)
        return
      }
      await task.submit(text, {
        conversation: conversationId, workflow: workflow.choice, attachments: prepared.refs,
        skills: direct ? { skip_personal_skills: true } : personal.choices,
        onConflict: () => { personal.reload(); menu.retry() },
        onAccepted: () => { attachments.reset(); setInput(''); personal.reset(); workflow.reset() },
      })
    } finally {
      runningRef.current = false
    }
  }

  async function sendWorkflow(text: string, receipts: ChatAttachment[], refs: AttachmentRef[] | undefined) {
    setRunning(true)
    if (!conversationId) setTitle(text || attachmentTitle(receipts))
    const sentAt = new Date().toISOString()
    const assistantId = `${Date.now()}-a`
    setMessages((prev) => [
      ...prev,
      { id: `${Date.now()}-u`, role: 'user', content: text, attachments: receipts, sentAt },
      { id: assistantId, role: 'assistant', content: '', sentAt },
    ])
    setInput('')

    function updateReply(update: (msg: ChatMessage) => ChatMessage) {
      setMessages((prev) => prev.map((msg) => msg.id === assistantId ? update(msg) : msg))
    }

    let confirmedConversation = conversationId
    function restoreDraft(interrupted: boolean, accepted = false) {
      if (refs) {
        setInput(text)
        // The server can bind files before the first SSE node arrives.
        // Never reuse possibly bound IDs to start a second conversation.
        if ((accepted || interrupted) && !confirmedConversation) attachments.requireReupload()
      }
      return interrupted ? '未确认运行结果，请先查看历史对话，避免重复执行。' : ''
    }

    try {
      stream.current = new AbortController()
      const response = await workspaceApi.runReleasedApp(workspaceId, appId, {
        query: text,
        attachments: refs,
        conversation_id: conversationId || undefined,
        inputs: Object.fromEntries(fields.map((field) => [field.name, field.value])),
      }, stream.current.signal)
      const result = await consumeWorkflowStream(response, {
        onConversation: id => {
          if (confirmedConversation && confirmedConversation !== id) throw new Error('会话不匹配')
          confirmedConversation = id
          setConversationId(id)
        },
        onNodes: (nodes) => {
          const nodeEvents = nodes.map(({ node_id, node_type, title, status, elapsed_time }) =>
            ({ node_id, node_type, title, status, elapsed_time }),
          )
          updateReply((msg) => ({ ...msg, nodeEvents }))
        },
        onMessage: (chunk) => updateReply((msg) => ({ ...msg, content: msg.content + chunk })),
      })
      if (result.status === 'succeeded') {
        attachments.reset()
        updateReply(msg => ({ ...msg, content: msg.content || '（未返回内容）' }))
      } else {
        const runError = restoreDraft(!!result.interrupted, response.ok) || result.message
        updateReply(msg => ({ ...msg, runError }))
      }
    } catch {
      const runError = restoreDraft(true)
      updateReply(msg => ({ ...msg, runError }))
    } finally {
      stream.current = undefined
      setRunning(false)
      setHistoryRevision((n) => n + 1)
    }
  }

  if (!active) return null

  const welcome = !opening && !showMessages && !conversationId
  const released = formatTimeAgoLabel(app.last_release_at)
  const historyProps = {
    history, disabled: running || opening,
    onOpen: (row: PlazaChatConversation) => {
      onHideDirectory()
      void openConversation(row)
    },
  }
  const identity = <>
    <span className="plaza-mark" data-mode={mode}><Icon size={20} aria-hidden /></span>
    <span className="plaza-heading-copy">
      <span className="plaza-heading-name" title={appName}>{appName}</span>
      <span className="plaza-heading-info" title={title || (app.last_release_at && new Date(app.last_release_at).toLocaleString('zh-CN'))}>
        {title || [agentModeLabel(mode), app.creator_name, released && `${released}${released === '刚刚' ? '' : '前'}发布`].filter(Boolean).join(' · ')}
      </span>
    </span>
  </>

  return (
    <div className="plaza-chat-main" data-mode={mode}>
      {/* 侧栏与完整历史共用当前智能体的会话列表和打开逻辑。 */}
      {historyTarget && !task.denied && createPortal(
        <DirectoryHistory {...historyProps} conversationId={conversationId}
          onShowAll={() => { onHideDirectory(); setDrawer(true) }} />,
        historyTarget,
      )}
      <header className="plaza-chat-header">
        {!mobile && collapsed && (
          <button className="plaza-icon-btn" type="button" aria-label="展开智能体列表" title="展开智能体列表" onClick={onShowDirectory}>
            <PanelLeftOpen size={18} aria-hidden />
          </button>
        )}
        <h1>{mobile ? (
          <button type="button" className="plaza-switch" aria-haspopup="dialog" aria-label={`切换智能体，当前为${appName}`} onClick={onShowDirectory}>
            {identity}<span className="plaza-switch-hint">切换<ChevronDown size={14} aria-hidden /></span>
          </button>
        ) : identity}</h1>
        <div className="plaza-tools">
          <button type="button" className="plaza-icon-btn" onClick={() => setDrawer(true)} disabled={task.denied}
            aria-label="历史对话" title="历史对话" aria-haspopup="dialog">
            <History size={17} aria-hidden /><span>历史对话</span>
          </button>
          <button type="button" className="btn btn-primary plaza-new" onClick={newChat} aria-label="新对话"
            title="新对话" disabled={opening || running}>
            <SquarePen size={16} aria-hidden /><span>新对话</span>
          </button>
        </div>
      </header>
      {task.denied ? (
        <div className="plaza-chat-state"><p role="alert">{task.error}</p>
          <button type="button" className="btn btn-secondary" onClick={onShowDirectory}>切换智能体</button>
        </div>
      ) : (
        <div className={`plaza-stage${welcome ? ' plaza-stage--start' : ''}`}>
          {error && <div role="alert" className="plaza-chat-error">{error}</div>}
          {welcome ? (
            <div className="plaza-welcome">
              <span className="plaza-mark plaza-hero" data-mode={mode}><Icon size={34} strokeWidth={1.7} aria-hidden /></span>
              <h2>{appName}</h2>
              <p>{app.description?.trim() || (userName ? `你好，${userName}。今天想聊点什么？` : '今天想聊点什么？')}</p>
            </div>
          ) : (
            <div className="plaza-chat-stream" ref={scrollRef} onScroll={onScroll}>
              {opening ? (
                <div className="plaza-chat-state" role="status"><LoaderCircle className="plaza-spin" />加载会话消息…</div>
              ) : !showMessages ? <div className="plaza-chat-state">暂无消息</div> : (
                <section className="plaza-messages" ref={listRef} aria-label="对话消息">
                  {hasMore && (
                    <button type="button" className="plaza-load-more" disabled={loadingOlder} onClick={() => void loadOlder()}>
                      {loadingOlder ? '加载更早消息…' : olderError ? '加载失败，点击重试' : '查看更早消息'}
                    </button>
                  )}
                  <PlazaChatMessages workspace={workspaceId} app={appId} messages={visibleMessages} userName={userName || '我'} appName={appName}
                    running={streaming || submitting || !!preview}
                    renderRun={(id, steps) => id === runId && conversationId === runConversation
                      ? <RunProgress task={task} previewPosition={preview?.position} />
                      : steps === false ? null : <HistoricalRun key={conversationId + ':' + id} workspace={workspaceId} app={appId}
                        conversation={conversationId} id={id} />} />
                  {harness && !task.run && <RunProgress task={task} />}
                </section>
              )}
            </div>
          )}
          <footer className="plaza-chat-footer">
            {away && (
              <button className="plaza-latest" type="button" aria-label="回到最新消息" title="回到最新消息" onClick={goToLatest}>
                <ArrowDown size={18} aria-hidden />
              </button>
            )}
            <div className="plaza-composer" {...attachments.dropZone(running || opening, selectFiles)}>
              {(!!attachments.rows.length || !!attachments.error || attachments.checking || !!attachments.notice) && !submitting && !streaming &&
                <ChatAttachments draft={attachments} previewOnly showFields={fileInputs.length > 0} canAdd={!mismatch} disabled={running || opening} />}
              {missingField && !fileReason && <div className="plaza-file-notice" role="status">
                <span>请先填写必填参数「{missingField}」。</span>
                <button type="button" className="plaza-icon-btn" disabled={opening || running} onClick={() => setEditing(fields)}>填写参数</button>
              </div>}
              {fileReason && <div className="plaza-file-notice" role="status">
                <span>{fileReason}{mismatch && '请移除不支持的文件，或切换工作流。'}
                  {refreshError && '刷新失败，请稍后重试。'}</span>
                <button type="button" className="plaza-icon-btn" disabled={refreshing} onClick={refresh}>
                  <RefreshCw size={13} aria-hidden className={refreshing ? 'plaza-spin' : ''} />刷新智能体
                </button>
                {!mismatch && <button type="button" className="plaza-icon-btn" aria-label="关闭文件提示"
                  onClick={() => setFileNotice(undefined)}><X size={14} /></button>}
              </div>}
              <form id="plaza-message-form" onSubmit={event => { event.preventDefault(); void send() }}>
                <textarea
                  ref={inputRef}
                  rows={1}
                  className="plaza-chat-input"
                  aria-label="输入消息"
                  placeholder={!harness ? '输入消息…' : menu.items.length ? '输入消息，或输入 / 选择工作流或技能' : '输入消息，或输入 / 选择技能'}
                  value={submitting ? '' : input}
                  onChange={(event) => setInput(event.target.value)}
                  onKeyDown={(event) => {
                    if (isFileShortcut(event)) {
                      event.preventDefault()
                      if (!event.repeat) pickFiles()
                      return
                    }
                    if (event.key !== 'Enter' || event.shiftKey || event.nativeEvent.isComposing || event.keyCode === 229) return
                    event.preventDefault()
                    if (!event.repeat) void send()
                  }}
                  disabled={opening}
                  readOnly={running}
                />
              </form>
              <div className="plaza-composer-actions">
                <PlazaComposerMenu count={pickerCount} max={pickerMax} disabled={running || opening}
                  attachmentLimitReached={attachments.rows.length >= max}
                  hint={pickerHint} unavailable={pickerUnavailable} onFiles={pickFiles}
                  formats={imageReason ? '文件' : fileKindReason ? '图片' : '图片和文件'}
                  onWorkflow={harness && menu.items.length ? () => workflow.setEditing(workflow.current?.binding_id ?? '') : undefined}
                  onParameters={fields.length ? () => setEditing(fields) : undefined} />
                {harness && <div className="plaza-agent-actions">
                  <PersonalSkills key={conversationId} state={personal} disabled={running || opening}
                    workflow={workflow} workflowError={menu.error} retryWorkflows={menu.retry}
                    slash={slash} clearSlash={() => { setInput(''); inputRef.current?.focus() }} />
                  <TaskPolicy task={task} disabled={attachments.uploading || opening} />
                </div>}
                {fileChoices.length > 1 && <Select aria-label="附件输入参数" value={fileField?.name ?? ''}
                  options={fileChoices.map(field => ({ value: field.name,
                    label: field.name + (field.type === 'file' ? '（单文件）' : '（文件列表）') }))}
                  onChange={field => { setSelectedFileField(field); setFileNotice(undefined) }}
                  disabled={opening || running} />}
                {!pickerUnavailable && <input type="file" ref={fileInput} multiple={!singleFile} hidden
                  accept={acceptedTypes}
                  disabled={opening || running}
                  onChange={event => {
                    selectFiles(Array.from(event.target.files ?? []))
                    event.target.value = ''
                  }} />}
                {fields.length > 0 && (
                  <button type="button" className="plaza-icon-btn plaza-parameter-button" onClick={() => setEditing(fields)}
                    disabled={opening || running} aria-label="对话参数" title="对话参数" aria-haspopup="dialog">
                    <SlidersHorizontal size={15} aria-hidden />对话参数 · {fields.length}
                  </button>
                )}
                {!harness && fields.length === 0 && <span className="plaza-workflow-label"><Workflow size={15} aria-hidden />工作流</span>}
                <button type="submit" form="plaza-message-form" className="plaza-send" disabled={!canSend || running || opening || slash != null || blocked}
                  aria-label={attachments.uploading ? '正在准备附件' : running ? '生成中' : '发送'}
                  title={attachments.uploading ? '正在准备附件…' : running ? '生成中…' : '发送'}>
                  {running ? <LoaderCircle size={18} className="plaza-spin" aria-hidden /> : <ArrowUp size={21} aria-hidden />}
                </button>
              </div>
            </div>
            <div className="plaza-shortcuts">Enter 发送<span>Shift + Enter 换行</span>
              {!running && attachments.rows.length > attachments.receipts.length && <span>发送时上传附件</span>}
            </div>
          </footer>
          {welcome && (mobile || collapsed) && <RecentConversations {...historyProps} onShowAll={() => setDrawer(true)} />}
        </div>
      )}
      {drawer && (
        <PlazaDialog label="历史对话" className="plaza-history-drawer" onDismiss={() => setDrawer(false)}>
          <PlazaChatHistory {...historyProps} conversationId={conversationId} onHide={() => setDrawer(false)} />
        </PlazaDialog>
      )}
      {editing && (
        <PlazaDialog label="对话参数" className="plaza-params" onDismiss={() => setEditing(null)}>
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
        </PlazaDialog>
      )}
    </div>
  )
}
