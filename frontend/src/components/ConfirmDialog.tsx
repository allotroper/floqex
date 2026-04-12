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

  if (!open) return null

  const backdropCls = ['modal-backdrop', backdropClassName].filter(Boolean).join(' ')

  return (
    <div className={backdropCls} onClick={() => !loading && onCancel()}>
      <div className="modal confirm-modal" onClick={(e) => e.stopPropagation()}>
        <h2>{title}</h2>
        {description ? <p className="text-muted">{description}</p> : null}
        <div className="confirm-actions">
          <button type="button" className="btn btn-secondary" onClick={onCancel} disabled={loading}>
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
        <button type="button" className="modal-close" onClick={() => !loading && onCancel()}>
          ×
        </button>
      </div>
    </div>
  )
}

