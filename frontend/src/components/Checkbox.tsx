import { Check } from 'lucide-react'
import './checkbox.css'

interface CheckboxProps {
  label: string
  checked: boolean
  onChange: (checked: boolean) => void
  disabled?: boolean
}

export default function Checkbox({ label, checked, onChange, disabled }: CheckboxProps) {
  return (
    <label className="fx-checkbox">
      <span className="fx-checkbox__control">
        <input
          type="checkbox"
          checked={checked}
          disabled={disabled}
          onChange={event => onChange(event.currentTarget.checked)}
        />
        <Check size={14} strokeWidth={3} aria-hidden="true" />
      </span>
      <span>{label}</span>
    </label>
  )
}
