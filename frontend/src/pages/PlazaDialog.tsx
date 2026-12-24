import { useLayoutEffect, useRef, type ReactNode } from 'react'

export default function PlazaDialog({ label, className, onDismiss, children }: {
  label: string
  className: string
  onDismiss: () => void
  children: ReactNode
}) {
  const ref = useRef<HTMLDialogElement>(null)
  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])

  return (
    <dialog ref={ref} className={`plaza-dialog ${className}`} aria-label={label}
      onCancel={onDismiss} onClick={(event) => { if (event.target === event.currentTarget) onDismiss() }}>
      {children}
    </dialog>
  )
}
