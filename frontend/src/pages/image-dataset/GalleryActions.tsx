import { useEffect, useRef, useState, type ReactNode } from 'react'
import { Ellipsis } from 'lucide-react'

export default function GalleryActions({ label, disabled, children }: { label: string; disabled?: boolean; children: ReactNode }) {
  const trigger = useRef<HTMLButtonElement>(null)
  const root = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  useEffect(() => {
    if (!open || disabled) return
    const outside = (event: PointerEvent) => {
      if (event.target instanceof Node && !root.current?.contains(event.target)) setOpen(false)
    }
    document.addEventListener('pointerdown', outside)
    return () => document.removeEventListener('pointerdown', outside)
  }, [open, disabled])

  return <div className="dataset-gallery-actions" ref={root}
    onBlur={event => { if (!event.currentTarget.contains(event.relatedTarget)) setOpen(false) }}
    onKeyDown={event => {
      if (event.key !== 'Escape' || !open) return
      event.stopPropagation()
      event.preventDefault()
      setOpen(false)
      trigger.current?.focus()
    }}>
    <button type="button" className="dataset-gallery-icon-button" ref={trigger} aria-label={label} title={label}
      aria-expanded={open && !disabled} disabled={disabled} onClick={() => setOpen(value => !value)}>
      <Ellipsis size={18} aria-hidden />
    </button>
    {open && !disabled && <div className="dataset-gallery-action-items" onClick={() => {
      setOpen(false)
      trigger.current?.focus()
    }}>{children}</div>}
  </div>
}
