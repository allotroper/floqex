import { useEffect, useId, useRef, useState } from 'react'
import { ChevronDown } from 'lucide-react'
import { apiResponseMode, type ApiResponseSettings } from '@/api/apiManagement'
import { workspaceApi, type AppReleaseInfo } from '@/api/workspace'

interface PublishMenuProps {
  workspaceId: string
  appId: string
  disabled: boolean
  publishing: boolean
  responseSettings?: ApiResponseSettings
  includeSteps?: boolean
  dirty: boolean
  onPublish: () => Promise<AppReleaseInfo | undefined>
}

function formatTime(raw?: string) {
  if (!raw) return '未发布'
  const date = new Date(raw)
  return Number.isNaN(date.getTime()) ? '时间暂不可用' : date.toLocaleString('zh-CN', { hour12: false })
}

export default function PublishMenu({ workspaceId, appId, disabled, publishing, responseSettings, includeSteps, dirty, onPublish }: PublishMenuProps) {
  const id = useId()
  const wrap = useRef<HTMLDivElement>(null)
  const trigger = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  const [receipt, setReceipt] = useState<AppReleaseInfo>()
  const [time, setTime] = useState('读取中…')

  // Harness returns a version ID. Read the persisted time, including on an idempotent publish.
  useEffect(() => {
    if (receipt?.last_release_at) {
      setTime(formatTime(receipt.last_release_at))
      return
    }
    const controller = new AbortController()
    const { signal } = controller
    setTime('读取中…')
    workspaceApi.getAppRelease(workspaceId, appId, signal).then(({ data }) => {
      if (signal.aborted) return
      const timestamp = data.data?.last_release_at
      setTime(data.status !== 0 || (receipt && !timestamp) ? '时间暂不可用' : formatTime(timestamp))
    }).catch(() => {
      if (!signal.aborted) setTime('时间暂不可用')
    })
    return () => controller.abort()
  }, [workspaceId, appId, receipt])

  useEffect(() => {
    if (!open) return
    function dismiss(event: Event) {
      if (!wrap.current?.contains(event.target as Node)) setOpen(false)
    }
    document.addEventListener('pointerdown', dismiss, true)
    document.addEventListener('focusin', dismiss)
    return () => {
      document.removeEventListener('pointerdown', dismiss, true)
      document.removeEventListener('focusin', dismiss)
    }
  }, [open])

  async function publish() {
    if (disabled || publishing) return
    const result = await onPublish()
    setOpen(false)
    if (result) setReceipt({ last_release_at: result.last_release_at })
  }

  return (
    <div ref={wrap} className="wf-publish-wrap" onKeyDown={event => {
      if (open && event.key === 'Escape') {
        event.preventDefault()
        event.stopPropagation()
        setOpen(false)
        trigger.current?.focus()
      }
    }}>
      <button
        ref={trigger}
        type="button"
        className="btn btn-sm wf-toolbar-publish"
        aria-haspopup="dialog"
        aria-expanded={open}
        aria-controls={open ? id : undefined}
        onClick={() => setOpen(value => !value)}
        disabled={disabled || publishing}
      >
        <span>{publishing ? '发布中…' : '发布'}</span>
        <ChevronDown size={14} aria-hidden className={`wf-toolbar-publish-chevron ${open ? 'wf-toolbar-publish-chevron--open' : ''}`} />
      </button>
      {open && (
        <div id={id} className="wf-publish-popover" role="dialog" aria-label="发布">
          <div className="wf-publish-popover-row">
            <span className="wf-publish-popover-label">上次发布时间</span>
            <span className="wf-publish-popover-time" aria-live="polite">{time}</span>
          </div>
          <div className="wf-publish-popover-row">
            <span className="wf-publish-popover-label">{includeSteps === undefined ? 'API 响应方式' : '响应方式'}</span>
            <span className="wf-publish-popover-time">{apiResponseMode(responseSettings).label}</span>
            {includeSteps !== undefined && <span className="wf-publish-popover-time">
              {includeSteps ? '广场用户和授权的 API 调用方可查看步骤正文及模型提供的思考内容。' : '广场和 API 仅输出最终结果。'}
            </span>}
            {dirty && <span className="wf-publish-popover-label">发布前会先保存当前编排。</span>}
          </div>
          <button
            type="button"
            className="btn btn-sm wf-toolbar-publish wf-publish-popover-btn"
            onClick={publish}
            disabled={disabled || publishing}
          >
            {publishing ? '发布中…' : '发布更新'}
          </button>
        </div>
      )}
    </div>
  )
}
