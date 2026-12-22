import { useId, useLayoutEffect, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { CircleAlert, Inbox, LoaderCircle, X } from 'lucide-react'

interface Props {
  title: string
  className: string
  icon?: ReactNode
  navigation?: ReactNode
  busy?: boolean
  onDismiss: () => void
  onEscape?: () => void
  children: ReactNode
}

export default function MemoryDialog({ title, className, icon, navigation, busy, onDismiss, onEscape, children }: Props) {
  const titleId = useId()
  const ref = useRef<HTMLDialogElement>(null)

  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])

  return createPortal(
    <dialog
      ref={ref}
      className={`mem-dialog ${className}`}
      aria-labelledby={titleId}
      onKeyDown={(event) => {
        event.stopPropagation()
        if (event.key !== 'Escape' || event.defaultPrevented || event.nativeEvent.isComposing) return
        // 连按 Esc 时浏览器的后续 cancel 事件可能不可取消。
        event.preventDefault()
        if (!busy && !event.repeat) (onEscape ?? onDismiss)()
      }}
      onCancel={(event) => {
        if (event.target !== event.currentTarget) return
        event.stopPropagation()
        event.preventDefault()
        if (!busy) (onEscape ?? onDismiss)()
      }}
      onClick={(event) => {
        event.stopPropagation()
        if (!busy && event.target === event.currentTarget) onDismiss()
      }}
    >
      <div className="mem-window">
        <header className="mem-header">
          <h2 id={titleId}>{icon}{title}</h2>
          {navigation}
          <button type="button" className="mem-icon-btn" aria-label="关闭" disabled={busy} onClick={onDismiss}>
            <X size={19} aria-hidden />
          </button>
        </header>
        {children}
      </div>
    </dialog>,
    document.body,
  )
}

export function MemoryFeedback({ loading, error, onRetry, children }: {
  loading?: boolean
  error?: string
  onRetry?: () => void
  children?: ReactNode
}) {
  return (
    <div className="mem-feedback" role={error ? 'alert' : 'status'}>
      {loading ? (
        <><LoaderCircle className="mem-spinner" aria-hidden />加载中…</>
      ) : error ? (
        <>
          <CircleAlert aria-hidden />
          {error}
          {onRetry && <button type="button" className="btn btn-secondary btn-sm" onClick={onRetry}>重试</button>}
        </>
      ) : (
        <><Inbox aria-hidden />{children}</>
      )}
    </div>
  )
}
