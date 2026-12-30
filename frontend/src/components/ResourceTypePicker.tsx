import { useId } from 'react'
import type { LucideIcon } from 'lucide-react'

interface ResourceTypeOption<T extends string> {
  value: T
  title: string
  description: string
  Icon: LucideIcon
  tone?: 'teal'
}

interface ResourceTypePickerProps<T extends string> {
  label: string
  options: readonly ResourceTypeOption<T>[]
  value: T
  onChange: (value: T) => void
  disabled?: boolean
}

export default function ResourceTypePicker<T extends string>({
  label, options, value, onChange, disabled,
}: ResourceTypePickerProps<T>) {
  const name = useId()
  return <div className="resource-type-grid" role="radiogroup" aria-label={label}>
    {options.map(({ value: option, title, description, Icon, tone }) => {
      const selected = value === option
      return <label key={option} className={`resource-type-card${selected ? ' resource-type-card--selected' : ''}`}>
        <input type="radio" name={name} value={option} checked={selected} disabled={disabled}
          onChange={() => onChange(option)} />
        <span className="resource-type-card__icon" data-tone={tone}>
          <Icon size={22} strokeWidth={1.8} aria-hidden />
        </span>
        <span className="resource-type-card__body">
          <span className="resource-type-card__title">{title}</span>
          <span className="resource-type-card__subtitle">{description}</span>
        </span>
      </label>
    })}
  </div>
}
