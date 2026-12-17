import { useId, useLayoutEffect, useRef, type KeyboardEvent } from 'react'

export type ConfirmVariant = 'danger' | 'primary'

export default function ConfirmDialog(props: {
  open: boolean
  title: string
  description?: string
  confirmText?: string
  cancelText?: string
  variant?: ConfirmVariant
  loading?: boolean
  backdropClassName?: string
  onConfirm: () => void
  onCancel: () => void
}) {
  const {
    open,
    title,
    description,
    confirmText = '确定',
    cancelText = '取消',
    variant = 'primary',
    loading = false,
    backdropClassName,
    onConfirm,
    onCancel,
  } = props

  const titleId = useId()
  const descriptionId = useId()
  const cancelRef = useRef<HTMLButtonElement>(null)
  const closeRef = useRef<HTMLButtonElement>(null)

  useLayoutEffect(() => {
    if (!open) return
    const trigger = document.activeElement
    cancelRef.current?.focus()
    return () => {
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus()
    }
  }, [open])

  if (!open) return null

  function handleKeyDown(event: KeyboardEvent<HTMLDivElement>) {
    event.stopPropagation()
    if (event.key === 'Escape') {
      event.preventDefault()
      if (!loading) onCancel()
    } else if (event.key === 'Tab') {
      const first = cancelRef.current
      const last = closeRef.current
      if (event.target === event.currentTarget || event.target === (event.shiftKey ? first : last)) {
        event.preventDefault()
        const next = event.shiftKey ? last : first
        next?.focus()
      }
    }
  }

  const backdropCls = ['modal-backdrop', backdropClassName].filter(Boolean).join(' ')

  return (
    <div className={backdropCls} onClick={() => !loading && onCancel()}>
      <div
        className="modal confirm-modal"
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        aria-describedby={description ? descriptionId : undefined}
        tabIndex={-1}
        onKeyDown={handleKeyDown}
        onClick={(e) => e.stopPropagation()}
      >
        <h2 id={titleId}>{title}</h2>
        {description ? <p id={descriptionId} className="text-muted">{description}</p> : null}
        <div className="confirm-actions">
          <button ref={cancelRef} type="button" className="btn btn-secondary" onClick={onCancel} disabled={loading}>
            {cancelText}
          </button>
          <button
            type="button"
            className={`btn ${variant === 'danger' ? 'btn-danger' : 'btn-primary'}`}
            onClick={onConfirm}
            disabled={loading}
          >
            {loading ? '处理中…' : confirmText}
          </button>
        </div>
        <button ref={closeRef} type="button" className="modal-close" aria-label="关闭" disabled={loading} onClick={onCancel}>
          ×
        </button>
      </div>
    </div>
  )
}

