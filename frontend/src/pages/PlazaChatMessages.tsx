import { Fragment, memo, useEffect, useMemo, useState, type ReactNode } from 'react'
import { Check, ChevronDown, CircleCheck, CircleX, Copy, Lightbulb, LoaderCircle, Sparkles } from 'lucide-react'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import type { WorkflowRunNode } from '@/api/workflow'
import { AttachmentHistory } from '@/components/ChatAttachments'
import type { ChatAttachment } from '@/api/chatAttachments'
import { showToast } from '@/utils/toast'

export type ChatMessage = {
  attachments?: ChatAttachment[]
  id: string
  runId?: string
  includeSteps?: boolean
  stepPreview?: boolean
  role: 'assistant' | 'user'
  content: string
  /** ISO 8601，来自服务端 created_at 或本地发送时刻 */
  sentAt?: string
  nodeEvents?: WorkflowRunNode[]
  runError?: string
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

function CopyReply({ content }: { content: string }) {
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) return
    const timer = window.setTimeout(() => setCopied(false), 1800)
    return () => window.clearTimeout(timer)
  }, [copied])

  async function copy() {
    try {
      await navigator.clipboard.writeText(content)
      setCopied(true)
    } catch {
      showToast('无法访问剪贴板，请手动复制回复')
    }
  }

  const label = copied ? '已复制' : '复制回复'
  return (
    <button type="button" className="plaza-icon-btn plaza-copy" aria-label={label} title={label}
      onClick={() => void copy()}>
      {copied ? <Check size={14} aria-hidden /> : <Copy size={14} aria-hidden />}
    </button>
  )
}

function RunSteps({ nodes, generating, failed }: { nodes: WorkflowRunNode[]; generating: boolean; failed: boolean }) {
  const last = nodes[nodes.length - 1]
  return (
    <details className="plaza-run">
      <summary>
        {generating ? <LoaderCircle className="plaza-spin" size={14} aria-hidden /> :
          failed ? <CircleX size={14} aria-hidden /> : <CircleCheck size={14} aria-hidden />}
        <span>{generating ? last.title : '运行记录'}</span>
        <span>{nodes.length} 个节点</span>
        <ChevronDown size={14} aria-hidden />
      </summary>
      <ol>
        {nodes.map((node) => (
          <li key={node.node_id}>
            {node.status === 'running' ? <LoaderCircle className="plaza-spin" size={14} aria-label="运行中" /> :
              node.status === 'succeeded' ? <CircleCheck size={14} aria-label="成功" /> :
                <CircleX size={14} aria-label={node.status === 'canceled' ? '已取消' : '失败'} />}
            <span>{node.title}</span>
            {node.elapsed_time != null && <span>{node.elapsed_time.toFixed(2)}s</span>}
          </li>
        ))}
      </ol>
    </details>
  )
}

function AssistantBody({ content, thinking, isThinking, stepPreview }: ReturnType<typeof parseRedactedThinking> & { stepPreview?: boolean }) {
  return (
    <>
      {thinking && (
        <details className="plaza-thinking" open={isThinking}>
          <summary>
            <Lightbulb size={15} aria-hidden />
            {isThinking ? '思考中…' : '思考过程'}
            <ChevronDown size={14} aria-hidden />
          </summary>
          <div>{thinking}</div>
        </details>
      )}
      {content && (
        <div className="plaza-chat-md">
          <ReactMarkdown
            remarkPlugins={[remarkGfm]}
            disallowedElements={stepPreview ? ['img', 'a'] : undefined}
            unwrapDisallowed
            components={{
              img: ({ src, alt }) => {
                if (!src) return null
                if (isVideoUrl(src)) return <video src={src} controls preload="metadata" />
                return <img src={src} alt={alt || '图片'} loading="lazy" />
              },
            }}
          >
            {content}
          </ReactMarkdown>
        </div>
      )}
    </>
  )
}

interface MessageProps {
  workspace?: string
  app?: string
  message: ChatMessage
  name: string
  generating: boolean
}

const Message = memo(function Message({ message, name, generating, workspace, app }: MessageProps) {
  const user = message.role === 'user'
  const time = formatPlazaMessageTime(message.sentAt)
  const parsed = useMemo(() => parseRedactedThinking(message.content), [message.content])
  const nodes = message.nodeEvents ?? []

  return (
    <article className={`plaza-chat-row${user ? ' plaza-chat-row--user' : ''}`}>
      <div className={user ? 'shell-avatar' : 'plaza-avatar'} aria-hidden>
        {user ? Array.from(name)[0].toUpperCase() : <Sparkles size={18} />}
      </div>
      <div className="plaza-message-body">
        <header>
          <strong title={name}>{name}</strong>
          {time && <time dateTime={message.sentAt}>{time}</time>}
          {message.stepPreview && <span className="plaza-step-preview" role="status">生成中</span>}
          {!user && !generating && !message.stepPreview && parsed.content.trim() && <CopyReply content={parsed.content} />}
        </header>
        {user ? (
          <>
            {workspace && app && <AttachmentHistory workspace={workspace} app={app} attachments={message.attachments} />}
            {message.content && <div className="plaza-user-text">{message.content}</div>}
          </>
        ) : (
          <>
            {nodes.length > 0 && (
              <RunSteps nodes={nodes} generating={generating} failed={!!message.runError} />
            )}
            <AssistantBody {...parsed} isThinking={parsed.isThinking && generating} stepPreview={message.stepPreview} />
            {generating && !message.content && !nodes.length && (
              <div className="plaza-hint" role="status">
                <LoaderCircle className="plaza-spin" size={15} aria-hidden />正在生成回复…
              </div>
            )}
            {message.runError && <div className="plaza-chat-error" role="alert">{message.runError}</div>}
          </>
        )}
      </div>
    </article>
  )
})

interface Props {
  workspace?: string
  app?: string
  messages: ChatMessage[]
  appName: string
  userName: string
  running: boolean
  renderRun?: (runId: string, includeSteps?: boolean) => ReactNode
}

export default function PlazaChatMessages({ messages, appName, userName, running, renderRun, workspace, app }: Props) {
  const today = messageCalendarKey(new Date().toISOString())
  return messages.map((message, index) => {
    const day = messageCalendarKey(message.sentAt)
    const previous = index ? messageCalendarKey(messages[index - 1].sentAt) : today
    return (
      <Fragment key={message.runId ? message.runId + ':' + message.role : message.id}>
        {day && day !== previous && (
          <div className="plaza-day" role="separator">{day === today ? '今天' : formatPlazaDateDividerLabel(day)}</div>
        )}
        <Message
          workspace={workspace} app={app}
          message={message}
          name={message.role === 'user' ? userName : appName}
          generating={running && index === messages.length - 1}
        />
        {message.role === 'user' && message.runId && renderRun?.(message.runId, message.includeSteps)}
      </Fragment>
    )
  })
}
