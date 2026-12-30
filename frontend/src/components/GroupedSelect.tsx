import { useEffect, useMemo, useRef, useState } from 'react'

export interface GroupedSelectOption {
  value: string
  label: string
}

export interface GroupedSelectGroup {
  key: string
  title: string
  subtitle?: string
  options: GroupedSelectOption[]
}

export interface GroupedSelectFooterAction {
  label: string
  onClick: () => void
}

interface GroupedSelectProps {
  'aria-labelledby'?: string
  value: string
  onChange: (value: string) => void
  groups: GroupedSelectGroup[]
  placeholder?: string
  disabled?: boolean
  /** 下拉底部操作（例如「新建」）；存在时即使无选项也可打开下拉 */
  footerAction?: GroupedSelectFooterAction
}

export default function GroupedSelect({
  'aria-labelledby': labelledBy,
  value,
  onChange,
  groups,
  placeholder,
  disabled,
  footerAction,
}: GroupedSelectProps) {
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

  const flatOptions = useMemo(
    () => groups.flatMap((g) => g.options.map((o) => ({ ...o, groupKey: g.key }))),
    [groups],
  )

  const currentLabel = flatOptions.find((opt) => opt.value === value)?.label

  const handleSelect = (v: string) => {
    if (disabled) return
    onChange(v)
    setOpen(false)
  }

  const isDisabled = Boolean(disabled) || (groups.length === 0 && !footerAction)

  return (
    <div
      className={`tf-select ${isDisabled ? 'tf-select--disabled' : ''}`}
      onKeyDown={(event) => {
        if (open && event.key === 'Escape') {
          event.preventDefault()
          event.stopPropagation()
          setOpen(false)
          btnRef.current?.focus()
        }
      }}
    >
      <button
        type="button"
        ref={btnRef}
        className={`tf-select-trigger ${open ? 'tf-select-trigger--open' : ''}`}
        onClick={() => {
          if (!isDisabled) setOpen((prev) => !prev)
        }}
        aria-haspopup="listbox"
        aria-labelledby={labelledBy}
        aria-expanded={open}
        disabled={isDisabled}
      >
        <span className={`tf-select-label ${!currentLabel ? 'tf-select-label--placeholder' : ''}`}>
          {currentLabel || placeholder || '请选择'}
        </span>
        <span className="tf-select-arrow" aria-hidden="true">
          ▾
        </span>
      </button>
      {open && !isDisabled && (
        <div ref={listRef} className="tf-select-dropdown">
          <ul className="tf-select-list" role="listbox">
            {groups.length === 0 && <li className="tf-select-empty">暂无数据</li>}
            {groups
              .filter((g) => (g.options ?? []).length > 0)
              .map((g) => (
                <li key={g.key} className="tf-select-group">
                  <div className="tf-select-group-head">
                    <div className="tf-select-group-title">{g.title}</div>
                    {g.subtitle ? <div className="tf-select-group-subtitle">{g.subtitle}</div> : null}
                  </div>
                  <ul className="tf-select-group-options">
                    {g.options.map((opt) => (
                      <li key={opt.value}>
                        <button
                          type="button"
                          className={`tf-select-option tf-select-option--indented ${
                            opt.value === value ? 'tf-select-option--active' : ''
                          }`}
                          onClick={() => handleSelect(opt.value)}
                        >
                          {opt.label}
                        </button>
                      </li>
                    ))}
                  </ul>
                </li>
              ))}
          </ul>
          {footerAction ? (
            <div className="tf-select-footer">
              <button
                type="button"
                className="tf-select-footer-btn"
                onClick={() => {
                  setOpen(false)
                  footerAction.onClick()
                }}
              >
                {footerAction.label}
              </button>
            </div>
          ) : null}
        </div>
      )}
    </div>
  )
}

