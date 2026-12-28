import { useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { Paperclip, Plus, SlidersHorizontal, Workflow } from 'lucide-react'
import { maxAttachments } from '@/api/chatAttachments'

type Props = {
  count: number
  max?: number
  disabled: boolean
  attachmentLimitReached?: boolean
  hint: string
  formats: string
  unavailable: string
  onFiles: () => void
  onWorkflow?: () => void
  onParameters?: () => void
}

const apple = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)

export function isFileShortcut(event: KeyboardEvent) {
  return !event.nativeEvent.isComposing && !event.shiftKey && !event.altKey && event.key.toLowerCase() === 'u' &&
    (apple ? event.metaKey && !event.ctrlKey : event.ctrlKey && !event.metaKey)
}

export default function PlazaComposerMenu({ count, max = maxAttachments, disabled, attachmentLimitReached, hint, formats, unavailable, onFiles, onWorkflow, onParameters }: Props) {
  const id = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState<'first' | 'last'>()
  const full = count >= max || attachmentLimitReached
  const disabledMenu = disabled || full && !onParameters && !onWorkflow
  const expanded = !!open && !disabledMenu

  useEffect(() => {
    if (!expanded) {
      if (open) setOpen(undefined)
      return
    }
    const popup = menu.current
    const button = trigger.current
    const stage = popup?.closest('.plaza-stage')
    const composer = popup?.offsetParent
    if (!popup || !button || !stage || !composer) return

    // Normally sit above the composer. When space is tight, cover only
    // as much of the draft as needed, leaving the action bar reachable.
    const fit = () => {
      const edge = stage.getBoundingClientRect().top + 8
      const available = button.getBoundingClientRect().top - edge - 8
      popup.style.maxHeight = Math.max(48, available) + 'px'
      const top = composer.getBoundingClientRect().top - 8 - popup.offsetHeight
      popup.style.translate = '0 ' + Math.max(0, edge - top) + 'px'
    }
    fit()
    const observer = new ResizeObserver(fit)
    observer.observe(stage)
    observer.observe(composer)
    observer.observe(popup)
    stage.addEventListener('scroll', fit)
    const items = popup.querySelectorAll<HTMLButtonElement>('[role=menuitem]:not(:disabled)')
    const target = items[open === 'last' ? items.length - 1 : 0]
    target?.focus({ preventScroll: true })
    if (open === 'last') popup.scrollTop = popup.scrollHeight
    function outside(event: Event) {
      if (!(event.target instanceof Node) || trigger.current?.contains(event.target) || menu.current?.contains(event.target)) return
      setOpen(undefined)
    }
    document.addEventListener('pointerdown', outside, true)
    document.addEventListener('focusin', outside, true)
    return () => {
      observer.disconnect()
      stage.removeEventListener('scroll', fit)
      document.removeEventListener('pointerdown', outside, true)
      document.removeEventListener('focusin', outside, true)
    }
  }, [expanded, full, open])

  function choose(action?: () => void) {
    setOpen(undefined)
    trigger.current?.focus({ preventScroll: true })
    action?.()
  }

  function navigate(event: KeyboardEvent<HTMLDivElement>) {
    if (event.key === 'Tab') {
      if (event.shiftKey) event.preventDefault()
      choose()
      return
    }
    if (event.key === 'Escape' || isFileShortcut(event)) {
      event.preventDefault()
      event.stopPropagation()
      if (!event.repeat) choose(event.key === 'Escape' || full ? undefined : onFiles)
      return
    }
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End'].includes(event.key)) return
    event.preventDefault()
    const items = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('[role=menuitem]:not(:disabled)'))
    const index = items.findIndex(item => item === document.activeElement)
    const next = event.key === 'Home' ? 0 : event.key === 'End' ? items.length - 1 : index + (event.key === 'ArrowUp' ? -1 : 1)
    items[(next + items.length) % items.length].focus()
  }

  return <>
    <button type="button" ref={trigger} className="plaza-icon-btn plaza-add-trigger" disabled={disabledMenu}
      aria-label="添加文件" title={full ? '已达到附件上限' : '添加文件'}
      aria-haspopup="menu" aria-expanded={expanded} aria-controls={expanded ? id : undefined}
      onKeyDown={event => {
        if (isFileShortcut(event)) {
          event.preventDefault()
          if (!event.repeat && !full) choose(onFiles)
        } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
          event.preventDefault()
          setOpen(event.key === 'ArrowUp' ? 'last' : 'first')
        }
      }}
      onClick={() => setOpen(expanded ? undefined : 'first')}>
      <Plus size={21} strokeWidth={2} aria-hidden />
    </button>
    {expanded && <div id={id} ref={menu} role="menu" aria-label="添加" className="plaza-add-menu" onKeyDown={navigate}>
      <div className="plaza-add-title" aria-hidden>添加 <span>{count}/{max}</span></div>
      <button role="menuitem" type="button" tabIndex={-1} disabled={full} title={full ? '已达到附件上限' : hint}
        aria-keyshortcuts={apple ? 'Meta+U' : 'Control+U'} onClick={() => choose(onFiles)}>
        <Paperclip size={18} aria-hidden />添加文件
        <span>{full ? '已达到附件上限' : unavailable || formats}</span>
        {!unavailable && !full && <kbd aria-hidden>{apple ? '⌘U' : 'Ctrl U'}</kbd>}
      </button>
      {onWorkflow && <button role="menuitem" type="button" tabIndex={-1} onClick={() => choose(onWorkflow)}>
        <Workflow size={18} aria-hidden />选择工作流
      </button>}
      {onParameters && <button role="menuitem" type="button" tabIndex={-1} onClick={() => choose(onParameters)}>
        <SlidersHorizontal size={18} aria-hidden />对话参数
      </button>}
    </div>}
  </>
}
