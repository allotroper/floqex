import type { PreProcessingRule } from '@/api/dataset'
import Checkbox from './Checkbox'

const options = [
  { rule: 'remove_extra_spaces', label: '删除多余空格、换行符和制表符' },
  { rule: 'remove_urls_emails', label: '删除所有 URL 和电子邮件地址' },
]

export default function DatasetPreprocessingOptions({ rules, onChange }: {
  rules: PreProcessingRule[]
  onChange: (rule: string, enabled: boolean) => void
}) {
  return (
    <div className="kb-step2-checkboxes">
      {options.map(({ rule, label }) => (
        <Checkbox
          key={rule}
          label={label}
          checked={rules.find(item => item.rule === rule)?.enabled ?? false}
          onChange={enabled => onChange(rule, enabled)}
        />
      ))}
    </div>
  )
}
