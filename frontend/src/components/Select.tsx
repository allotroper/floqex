import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { Check, ChevronDown, type LucideIcon } from 'lucide-react'

export interface SelectOption {
  value: string
  label: string
  icon?: LucideIcon
  hint?: string
  disabled?: boolean
  group?: string
}

interface SelectProps {
  id?: string
  'aria-label'?: string
  className?: string
  title?: string
  value: string
  onChange: (value: string) => void
  options: SelectOption[]
  placeholder?: string
  disabled?: boolean
  hasMore?: boolean
  loadingMore?: boolean
  onLoadMore?: () => void
}

export default function Select({
  id, 'aria-label': label, className, title, value, onChange, options, placeholder,
  disabled, hasMore, loadingMore, onLoadMore,
}: SelectProps) {
  const listId = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const menu = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [active, setActive] = useState(-1)
  const selected = options.findIndex(option => option.value === value)
  const current = options[selected]
  const hasHints = options.some(option => option.hint)
  const count = options.length + (hasMore ? 1 : 0)

  function enabled(index: number) {
    return index === options.length ? hasMore && !loadingMore : options[index] && !options[index].disabled
  }

  function next(start: number, step: number) {
    for (let i = start; i >= 0 && i < count; i += step) {
      if (enabled(i)) return i
    }
    return -1
  }

  function show(fromEnd = false) {
    if (trigger.current?.matches(':disabled')) return
    trigger.current?.focus({ preventScroll: true })
    setActive(enabled(selected) ? selected : fromEnd ? next(count - 1, -1) : next(0, 1))
    setOpen(true)
  }

  function choose(index: number) {
    if (!enabled(index) || trigger.current?.matches(':disabled')) return
    if (index === options.length) {
      onLoadMore?.()
      return
    }
    setOpen(false)
    if (index !== selected) onChange(options[index].value)
  }

  function handleKeyDown(event: KeyboardEvent<HTMLButtonElement>) {
    if (event.nativeEvent.isComposing) return
    const key = event.key
    if (key === 'Tab') {
      setOpen(false)
      return
    }
    if (key === 'Escape' && !open) return
    if (!['ArrowDown', 'ArrowUp', 'Home', 'End', 'Enter', ' ', 'Escape'].includes(key)) return
    event.stopPropagation()
    event.preventDefault()
    if (key === 'Escape') setOpen(false)
    else if (key === 'Home' || key === 'End') {
      setOpen(true)
      setActive(key === 'Home' ? next(0, 1) : next(count - 1, -1))
    } else if (!open) show(key === 'ArrowUp')
    else if (key === 'Enter' || key === ' ') choose(active)
    else {
      const step = key === 'ArrowDown' ? 1 : -1
      const index = next(active + step, step)
      if (index >= 0) setActive(index)
    }
  }

  // Keep the list out of clipped scroll panels, but inside the active modal dialog.
  useLayoutEffect(() => {
    if (!open) return
    const button = trigger.current!
    const list = menu.current
    if (!list || button.matches(':disabled')) {
      setOpen(false)
      return
    }
    function position() {
      if (!list) return
      const rect = button.getBoundingClientRect()
      const vw = document.documentElement.clientWidth
      const vh = window.innerHeight
      if (!rect.width || rect.bottom < 0 || rect.top > vh) {
        setOpen(false)
        return
      }
      const width = Math.min(Math.max(rect.width, hasHints ? 248 : 168), vw - 16)
      list.style.width = width + 'px'
      list.style.left = Math.max(8, Math.min(rect.left, vw - width - 8)) + 'px'
      const below = vh - rect.bottom - 12
      const above = rect.top - 12
      const maxHeight = hasHints ? 352 : 280
      const up = below < Math.min(maxHeight, list.scrollHeight + 2) && above > below
      list.style.maxHeight = Math.min(maxHeight, up ? above : below) + 'px'
      list.style.top = up ? 'auto' : rect.bottom + 4 + 'px'
      list.style.bottom = up ? vh - rect.top + 4 + 'px' : 'auto'
    }
    function outside(event: PointerEvent) {
      const target = event.target as Node
      if (!button.contains(target) && !list?.contains(target)) setOpen(false)
    }
    position()
    const observer = new ResizeObserver(position)
    observer.observe(button)
    document.addEventListener('pointerdown', outside, true)
    window.addEventListener('resize', position)
    window.addEventListener('scroll', position, true)
    return () => {
      observer.disconnect()
      document.removeEventListener('pointerdown', outside, true)
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', position, true)
    }
  }, [open, disabled, count, hasHints])

  useLayoutEffect(() => {
    if (open && active >= 0) {
      document.getElementById(listId + '-' + active)?.scrollIntoView({ block: 'nearest' })
    }
  }, [active, open, listId])

  const optionId = (index: number) => listId + '-' + index
  return (
    <div className={['tf-select', disabled && 'tf-select--disabled', className].filter(Boolean).join(' ')}>
      <button
        ref={trigger}
        id={id}
        type="button"
        role="combobox"
        className={`tf-select-trigger ${open ? 'tf-select-trigger--open' : ''}`}
        aria-label={label}
        title={title ?? current?.label}
        aria-controls={open ? listId : undefined}
        aria-expanded={open}
        aria-activedescendant={open && active >= 0 && active < count ? optionId(active) : undefined}
        disabled={disabled}
        onClick={() => open ? setOpen(false) : show()}
        onKeyDown={handleKeyDown}
        onBlur={() => setOpen(false)}
      >
        <span className={`tf-select-label ${!current ? 'tf-select-label--placeholder' : ''}`}>
          {current?.label ?? placeholder ?? '请选择'}
        </span>
        <ChevronDown className="tf-select-arrow" size={16} aria-hidden />
      </button>
      {open && !disabled && createPortal(
        <div
          ref={menu}
          className="tf-select-dropdown tf-select-popup"
          id={listId}
          role="listbox"
          aria-label={label}
          onMouseDown={event => { event.preventDefault(); event.stopPropagation() }}
          onClick={event => event.stopPropagation()}
        >
          {!count && <div className="tf-select-empty">暂无数据</div>}
          {options.map(({ value: key, label: text, icon: Icon, hint, disabled: unavailable, group }, index) => (
            <div key={key} role="presentation">
              {group && group !== options[index - 1]?.group && <div className="tf-select-heading">{group}</div>}
              <div
                id={optionId(index)}
                role="option"
                className="tf-select-option"
                aria-selected={index === selected}
                aria-disabled={unavailable}
                data-highlighted={active === index}
                onClick={() => choose(index)}
              >
                {Icon && <Icon size={16} aria-hidden />}
                <span>{text}</span>
                {hint && <span className="tf-select-hint">{hint}</span>}
                {index === selected && <Check size={16} strokeWidth={2.5} aria-hidden />}
              </div>
            </div>
          ))}
          {hasMore && (
            <div id={optionId(options.length)} role="option" aria-selected={false} aria-disabled={loadingMore}
              className="tf-select-option tf-select-load-more" data-highlighted={active === options.length}
              onClick={() => choose(options.length)}>
              {loadingMore ? '加载中…' : '加载更多'}
            </div>
          )}
        </div>,
        trigger.current?.closest('dialog[open]') ?? document.body,
      )}
    </div>
  )
}
