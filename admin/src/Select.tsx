import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { Check, ChevronDown } from 'lucide-react'

interface SelectProps {
  label: string
  value: string
  options: readonly { value: string; label: string }[]
  onChange: (value: string) => void
}

export default function Select({ label, value, options, onChange }: SelectProps) {
  const id = useId()
  const root = useRef<HTMLDivElement>(null)
  const list = useRef<HTMLUListElement>(null)
  const [active, setActive] = useState<number | null>(null)
  const selected = options.findIndex(option => option.value === value)
  const open = active !== null && !!options[active]

  useLayoutEffect(() => {
    const control = root.current
    const menu = list.current
    if (!open || !control || !menu) return
    const position = () => {
      const { top, bottom } = control.getBoundingClientRect()
      const below = window.innerHeight - bottom
      const above = below < 300 && top > below
      menu.dataset.above = String(above)
      menu.style.maxHeight = Math.min(280, Math.max(0, (above ? top : below) - 14)) + 'px'
    }
    const dismiss = (event: PointerEvent) => {
      if (!control.contains(event.target as Node)) setActive(null)
    }
    position()
    document.addEventListener('pointerdown', dismiss)
    window.addEventListener('resize', position)
    window.addEventListener('scroll', position)
    return () => {
      document.removeEventListener('pointerdown', dismiss)
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', position)
    }
  }, [open])

  useLayoutEffect(() => {
    if (active !== null) list.current?.children[active]?.scrollIntoView({ block: 'nearest' })
  }, [active])

  function choose(index: number) {
    setActive(null)
    if (index !== selected) onChange(options[index].value)
  }

  function handleKey(event: KeyboardEvent<HTMLButtonElement>) {
    const key = event.key
    if (key === 'Tab') {
      setActive(null)
      return
    }
    if (key === 'Escape' && open) {
      setActive(null)
      event.stopPropagation()
    } else if (key === 'ArrowDown' || key === 'ArrowUp') {
      const direction = key === 'ArrowDown' ? 1 : -1
      setActive(((active ?? selected) + direction + options.length) % options.length)
    } else if (key === 'Home' || key === 'End') {
      setActive(key === 'Home' ? 0 : options.length - 1)
    } else if ((key === 'Enter' || key === ' ') && event.repeat) {
      event.preventDefault()
      return
    } else return
    event.preventDefault()
  }

  return <div ref={root} className="select">
    <button type="button" role="combobox" aria-label={label} aria-expanded={open}
      aria-controls={open ? id : undefined} aria-activedescendant={open ? `${id}-${active}` : undefined}
      disabled={!options.length} onKeyDown={handleKey} onBlur={() => setActive(null)}
      onClick={event => {
        // Enter and Space activate the button with a zero-click-count event.
        if (!open) setActive(Math.max(selected, 0))
        else if (event.detail === 0) choose(active)
        else setActive(null)
      }}>
      <span>{options[selected]?.label}</span><ChevronDown size={16} aria-hidden="true" />
    </button>
    {open && <ul id={id} ref={list} role="listbox" aria-label={label} onMouseDown={event => event.preventDefault()}>
      {options.map((option, index) => <li key={option.value} role="option" aria-selected={index === selected}
        id={`${id}-${index}`} data-active={active === index}
        onMouseMove={() => setActive(index)} onClick={() => choose(index)}>
        {option.label}{index === selected && <Check size={15} aria-hidden="true" />}
      </li>)}
    </ul>}
  </div>
}
