import { isWorkflowValueField, type WorkflowInputField } from '@/api/apiManagement'
import Select from '@/components/Select'
import { inputExamples } from './operations'

export default function WorkflowInputs({ fields, inputs, disabled, onChange }: {
  fields: WorkflowInputField[]
  inputs?: Record<string, string>
  disabled: boolean
  onChange: (inputs: Record<string, string>) => void
}) {
  const values = new Map(Object.entries(inputs ?? {}))
  function update(name: string, value?: string) {
    const next = new Map(values)
    if (value === undefined) next.delete(name)
    else next.set(name, value)
    onChange(Object.fromEntries(next))
  }

  return <div className="api-start-inputs">
    <h3>开始节点参数 <code>inputs</code></h3>
    {fields.filter(isWorkflowValueField).map(({ name, type, required, has_default }, index) => {
      const id = 'debug-input-' + index
      const raw = values.get(name)
      const emptyString = type === 'string' && raw === ''
      const hint = required ? '必填' : has_default ? '省略时使用默认值' : '选填'
      const props = { id, disabled, value: raw ?? '', 'aria-label': name }
      return <div className="api-input" key={name}>
        <div className="api-query-label">
          <label htmlFor={id}>
            <span>{name}</span>{required && <em>*</em>}
            <code>{type}</code>
            {!required && has_default && <small>有默认值</small>}
          </label>
          {type === 'string' && !raw && <button type="button" className="api-text-button" disabled={disabled}
            aria-pressed={emptyString} onClick={() => update(name, emptyString ? undefined : '')}>
            {emptyString ? '取消空字符串' : '发送空字符串'}
          </button>}
        </div>
        {type === 'bool' ? <Select {...props} onChange={value => update(name, value || undefined)}
          options={[
            { value: '', label: required ? '请选择' : has_default ? '省略（使用默认值）' : '省略' },
            { value: 'true', label: 'true' }, { value: 'false', label: 'false' },
          ]} />
          : type === 'int' || type === 'float'
            ? <input {...props} inputMode={type === 'int' ? 'numeric' : 'decimal'} autoComplete="off" aria-required={required}
              placeholder={hint + '，例如 ' + inputExamples[type]} onChange={e => update(name, e.target.value || undefined)} />
            : <textarea {...props} rows={2} spellCheck={false} autoComplete="off" aria-required={required}
              placeholder={emptyString ? '将发送空字符串 ""' : type === 'string' ? hint + '，输入文本' : hint + '，例如 ' + inputExamples[type]}
              onChange={e => update(name, e.target.value || undefined)} />}
      </div>
    })}
  </div>
}
