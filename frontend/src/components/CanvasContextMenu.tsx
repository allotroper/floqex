import { useLayoutEffect, useRef, type KeyboardEvent, type ReactNode } from 'react'

export type CanvasMenuAnchor = { x: number; y: number; origin: HTMLElement | SVGElement }

// Flip the popup at the viewport boundary without moving its insertion point.
export function menuOffset(at: number, size: number, available: number) {
  return Math.max(6, at + size + 6 <= available ? at : at - size)
}

export default function CanvasContextMenu({ anchor, label, className, close, children }: {
  anchor: CanvasMenuAnchor
  label: string
  className: string
  close: () => void
  children: ReactNode
}) {
  const menu = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    const el = menu.current!
    const rect = el.parentElement!.getBoundingClientRect()
    el.style.left = menuOffset(anchor.x - rect.left, el.offsetWidth, rect.width) + 'px'
    el.style.top = menuOffset(anchor.y - rect.top, el.offsetHeight, rect.height) + 'px'
    const first = el.querySelector<HTMLButtonElement>('button:enabled') ?? el
    first.focus({ preventScroll: true })
    const outside = (e: Event) => {
      if (!el.contains(e.target as Node)) close()
    }
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    document.addEventListener('wheel', outside, true)
    document.addEventListener('scroll', outside, true)
    window.addEventListener('resize', close)
    window.addEventListener('blur', close)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
      document.removeEventListener('wheel', outside, true)
      document.removeEventListener('scroll', outside, true)
      window.removeEventListener('resize', close)
      window.removeEventListener('blur', close)
    }
  }, [anchor, close])

  function keyDown(e: KeyboardEvent<HTMLDivElement>) {
    if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault()
      e.stopPropagation()
      close()
      anchor.origin.focus({ preventScroll: true })
      return
    }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return
    e.preventDefault()
    const active = document.activeElement
    const panel = active?.closest('[role="menu"]') ?? e.currentTarget
    const items = Array.from(panel.querySelectorAll<HTMLButtonElement>('button:enabled'))
      .filter(item => item.closest('[role="menu"]') === panel)
    const index = items.findIndex(el => el === active)
    const next = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : index + (e.key === 'ArrowUp' ? -1 : 1)
    if (items.length) items[(next + items.length) % items.length].focus()
  }

  return <div ref={menu} className={className} role="menu" aria-label={label} tabIndex={-1}
    onContextMenu={e => { e.preventDefault(); e.stopPropagation() }} onKeyDown={keyDown}>
    {children}
  </div>
}
