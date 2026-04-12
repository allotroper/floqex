import { useEffect, useRef, useState } from 'react'

export interface SelectOption {
  value: string
  label: string
}

interface SelectProps {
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
  value,
  onChange,
  options,
  placeholder,
  disabled,
  hasMore,
  loadingMore,
  onLoadMore,
}: SelectProps) {
  const [open, setOpen] = useState(false)
  const btnRef = useRef<HTMLButtonElement | null>(null)
  const listRef = useRef<HTMLDivElement | null>(null)

  useEffect(() => {
    if (!open) return
    const handleClickOutside = (e: MouseEvent) => {
      if (
        btnRef.current &&
        !btnRef.current.contains(e.target as Node) &&
        listRef.current &&
        !listRef.current.contains(e.target as Node)
      ) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', handleClickOutside)
    return () => document.removeEventListener('mousedown', handleClickOutside)
  }, [open])

  const currentLabel = options.find((opt) => opt.value === value)?.label

  const handleSelect = (v: string) => {
    if (disabled) return
    onChange(v)
    setOpen(false)
  }

  return (
    <div className={`tf-select ${disabled ? 'tf-select--disabled' : ''}`}>
      <button
        type="button"
        ref={btnRef}
        className={`tf-select-trigger ${open ? 'tf-select-trigger--open' : ''}`}
        onClick={() => {
          if (!disabled) setOpen((prev) => !prev)
        }}
        aria-haspopup="listbox"
        aria-expanded={open}
        disabled={disabled}
      >
        <span className={`tf-select-label ${!currentLabel ? 'tf-select-label--placeholder' : ''}`}>
          {currentLabel || placeholder || '请选择'}
        </span>
        <span className="tf-select-arrow" aria-hidden="true">
          ▾
        </span>
      </button>
      {open && !disabled && (
        <div ref={listRef} className="tf-select-dropdown">
          <ul className="tf-select-list" role="listbox">
            {options.length === 0 && (
              <li className="tf-select-empty">暂无数据</li>
            )}
            {options.map((opt) => (
              <li key={opt.value}>
                <button
                  type="button"
                  className={`tf-select-option ${opt.value === value ? 'tf-select-option--active' : ''}`}
                  onClick={() => handleSelect(opt.value)}
                >
                  {opt.label}
                </button>
              </li>
            ))}
            {hasMore && (
              <li className="tf-select-load-more">
                <button
                  type="button"
                  className="tf-select-load-more-btn"
                  disabled={loadingMore}
                  onClick={(e) => {
                    e.stopPropagation()
                    onLoadMore?.()
                  }}
                >
                  {loadingMore ? '加载中...' : '加载更多'}
                </button>
              </li>
            )}
          </ul>
        </div>
      )}
    </div>
  )
}
