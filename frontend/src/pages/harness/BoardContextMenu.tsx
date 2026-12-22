import { useLayoutEffect, useRef, type KeyboardEvent } from 'react'
import { Bot, LockKeyhole, Trash2, Workflow } from 'lucide-react'
import type { Point } from './graphLayout'

export type MenuTarget = {
  x: number
  y: number
  point: Point
  origin: HTMLElement
  node?: { key: string; name: string; removable: boolean }
}

export function isDeleteKey(e: KeyboardEvent) {
  return (e.key === 'Backspace' || e.key === 'Delete') && e.currentTarget === e.target
    && !e.defaultPrevented && !e.repeat && !e.nativeEvent.isComposing
    && !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey
}

// Keep the popup inside the visible board. Its anchor in the draft stays
// fixed even when there isn't space to the right or below the pointer.
export function menuOffset(at: number, size: number, available: number) {
  return Math.max(6, at + size + 6 <= available ? at : at - size)
}

export default function BoardContextMenu({ target, full, add, remove, close }: {
  target: MenuTarget
  full: boolean
  add: (type: 'role' | 'workflow', at: Point) => void
  remove: (key: string) => void
  close: () => void
}) {
  const menu = useRef<HTMLDivElement>(null)
  const { node, point, origin } = target
  function dismiss() {
    close()
    origin.focus({ preventScroll: true })
  }
  useLayoutEffect(() => {
    const el = menu.current!
    const rect = el.parentElement!.getBoundingClientRect()
    el.style.left = menuOffset(target.x - rect.left, el.offsetWidth, rect.width) + 'px'
    el.style.top = menuOffset(target.y - rect.top, el.offsetHeight, rect.height) + 'px'
    const first = el.querySelector<HTMLButtonElement>('button:enabled') ?? el
    first.focus({ preventScroll: true })
    const outside = (e: Event) => {
      if (!el.contains(e.target as Node)) close()
    }
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('wheel', outside, true)
    document.addEventListener('scroll', outside, true)
    window.addEventListener('resize', close)
    window.addEventListener('blur', close)
    return () => {
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('wheel', outside, true)
      document.removeEventListener('scroll', outside, true)
      window.removeEventListener('resize', close)
      window.removeEventListener('blur', close)
    }
  }, [target, close])

  function keyDown(e: KeyboardEvent<HTMLDivElement>) {
    if (e.key === 'Escape' || e.key === 'Tab') {
      e.preventDefault()
      e.stopPropagation()
      dismiss()
      return
    }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(e.key)) return
    e.preventDefault()
    const items = Array.from(e.currentTarget.querySelectorAll<HTMLButtonElement>('button:enabled'))
    const index = items.findIndex(el => el === document.activeElement)
    const next = e.key === 'Home' ? 0 : e.key === 'End' ? items.length - 1 : index + (e.key === 'ArrowUp' ? -1 : 1)
    if (items.length) items[(next + items.length) % items.length].focus()
  }

  return <div ref={menu} className="rg-context" role="menu" aria-label={node ? '节点操作' : '添加节点'} tabIndex={-1}
    onContextMenu={e => e.preventDefault()} onKeyDown={keyDown}>
    <div className="rg-context-title" title={node?.name}>{node?.name ?? '添加节点'}</div>
    {node ? node.removable
      ? <button type="button" role="menuitem" className="rg-context-delete" onClick={() => { dismiss(); remove(node.key) }}>
        <Trash2 size={16} aria-hidden />删除节点<kbd aria-hidden>⌫</kbd>
      </button>
      : <button type="button" role="menuitem" disabled><LockKeyhole size={16} aria-hidden />固定节点，无法删除</button>
      : <>
        <button type="button" role="menuitem" disabled={full} onClick={() => add('role', point)}>
          <Bot size={17} aria-hidden />添加角色{full && <small>已达上限</small>}
        </button>
        <button type="button" role="menuitem" onClick={() => add('workflow', point)}>
          <Workflow size={17} aria-hidden />添加工作流
        </button>
      </>}
  </div>
}
