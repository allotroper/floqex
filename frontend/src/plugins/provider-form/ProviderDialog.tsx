import { useEffect, useId, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import './provider-form.css'

interface ProviderDialogProps {
  title: string
  submitLabel: string
  busy: boolean
  ready: boolean
  error: string
  onSave: () => void
  onClose: () => void
  children: ReactNode
  confirmation?: ReactNode
}

export default function ProviderDialog({
  title, submitLabel, busy, ready, error, onSave, onClose, children, confirmation,
}: ProviderDialogProps) {
  const titleId = useId()
  const dialogRef = useRef<HTMLDialogElement>(null)

  useEffect(() => {
    const dialog = dialogRef.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])

  return createPortal(
    <dialog
      ref={dialogRef}
      className="provider-dialog"
      aria-labelledby={titleId}
      onKeyDown={(event) => event.stopPropagation()}
      onCancel={(event) => {
        event.preventDefault()
        if (!busy) onClose()
      }}
      onClick={(event) => {
        event.stopPropagation()
        if (!busy && event.target === event.currentTarget) onClose()
      }}
    >
      <form
        className="modal"
        noValidate
        onSubmit={(event) => {
          event.preventDefault()
          event.stopPropagation()
          if (!busy && ready) onSave()
        }}
      >
        <h2 id={titleId}>{title}</h2>
        <div className="modal-body">
          <fieldset disabled={busy || !ready}>{children}</fieldset>
        </div>
        {error && <div className="error-msg" role="alert">{error}</div>}
        <div className="modal-actions">
          <button type="button" className="btn btn-secondary" onClick={onClose} disabled={busy}>取消</button>
          <button type="submit" className="btn btn-primary" disabled={busy || !ready}>
            {busy ? '处理中…' : submitLabel}
          </button>
        </div>
        <button type="button" className="modal-close" onClick={onClose} aria-label="关闭" disabled={busy}>
          ×
        </button>
      </form>
      {confirmation}
    </dialog>,
    document.body,
  )
}
