import type { ReactNode } from 'react'
import { Check, Minus } from 'lucide-react'
import './checkbox.css'

interface CheckboxProps {
  label: ReactNode
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
  indeterminate?: boolean
}

export default function Checkbox({ label, checked, onChange, disabled, indeterminate = false }: CheckboxProps) {
  const Mark = indeterminate ? Minus : Check
  return (
    <label className="fx-checkbox">
      <span className="fx-checkbox__control">
        <input
          type="checkbox"
          ref={input => { if (input) input.indeterminate = indeterminate }}
          checked={checked}
          disabled={disabled}
          onChange={event => onChange(event.currentTarget.checked)}
        />
        <Mark size={14} strokeWidth={3} aria-hidden="true" />
      </span>
      <span>{label}</span>
    </label>
  )
}
