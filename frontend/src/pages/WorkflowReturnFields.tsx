import type { WorkflowNode, WorkflowReturnField } from '@/api/workflow'
import { fieldTypes } from '@/api/workflowValue'
import Select from '@/components/Select'
import { Braces, X } from 'lucide-react'
import NodeSettingsSection from './workflow/NodeSettingsSection'
import { isLegacyReaderOutput } from './workflow/display'
import type { NodeFailure } from './workflowFailures'

const types = Object.entries(fieldTypes).map(([value, label]) => ({ value, label }))
const boolOptions = [{ value: 'true', label: 'true' }, { value: 'false', label: 'false' }]

function constant(name: string, type: string): WorkflowReturnField {
  const value = type === 'bool' ? false : type === 'array' ? [] : type === 'object' ? {} : ''
  return { name, type, source: 'constant', value }
}

export default function WorkflowReturnFields({ fields, upstream, onChange, issue, locating }: {
  fields: WorkflowReturnField[]
  upstream: WorkflowNode[]
  onChange: (fields: WorkflowReturnField[]) => void
  issue?: NodeFailure
  locating?: boolean
}) {
  const refs = upstream.flatMap(n => (n.slug === 'start' ? n.inputs?.data ?? [] : n.outputs?.data ?? [])
    .filter(o => o.name && (!o.type || Object.prototype.hasOwnProperty.call(fieldTypes, o.type)))
    .map(o => ({
      value: JSON.stringify([n.id, o.name]),
      label: n.name + ' · ' + o.name + ' (' + (o.type || 'string') + ')',
      node_id: n.id, field: o.name, type: o.type || 'string',
      disabled: n.slug === 'file_read' && isLegacyReaderOutput(o),
    })))
  const selectable = refs.filter(ref => !ref.disabled)
  const replace = (index: number, field: WorkflowReturnField) =>
    onChange(fields.map((old, i) => i === index ? field : old))
  return (
    <NodeSettingsSection title="返回字段" icon={Braces} summary={fields.length ? fields.length + ' 个' : '未配置'}
      issue={issue} locating={locating} invalidBody={!!issue}
      add={{ label: '添加返回字段', run: () => onChange([...fields, constant('', 'string')]) }}>
      <p className="text-muted wf-editor-empty">可选，供 Agent 映射参数或审核结果。</p>
      {fields.map((f, i) => {
        const title = '返回字段 ' + (f.name || i + 1)
        const source = f.source === 'constant' ? 'constant' : JSON.stringify([f.node_id, f.field])
        const current = refs.find(r => r.value === source && r.type === f.type)
        const missing = f.source === 'node' && !current
        const options = current?.disabled ? [current, ...selectable] : selectable
        return <div key={i} className="wf-editor-param-card">
          <div className="wf-editor-param-row">
            <input type="text" placeholder="字段名" aria-label={'返回字段 ' + (i + 1) + ' 的名称'} value={f.name}
              onChange={e => replace(i, { ...f, name: e.target.value })} />
            <Select className="wf-param-type" aria-label={title + ' 的类型'} options={types} value={f.type}
              disabled={f.source === 'node'} onChange={type => replace(i, constant(f.name, type))} />
            <button type="button" className="wf-editor-remove-btn" aria-label={'移除' + title}
              onClick={() => onChange(fields.filter((_, j) => i !== j))}><X size={16} aria-hidden /></button>
          </div>
          <div className="wf-editor-param-value">
            <Select aria-label={title + ' 的来源'} value={source} placeholder="重新选择上游参数"
              options={[{ value: 'constant', label: '常量' }, ...options]} onChange={key => {
                const ref = selectable.find(r => r.value === key)
                replace(i, ref
                  ? { name: f.name, source: 'node', node_id: ref.node_id, field: ref.field, type: ref.type }
                  : constant(f.name, f.type))
              }} />
          </div>
          {missing && <div className="wf-run-input-error">上游字段已失效，请重新选择来源。</div>}
          {f.source === 'constant' && <div className="wf-editor-param-value">
            {f.type === 'bool'
              ? <Select aria-label={title + ' 的值'} options={boolOptions} value={String(f.value)}
                  onChange={value => replace(i, { ...f, value: value === 'true' })} />
              : <textarea aria-label={title + ' 的值'} rows={['object', 'array'].includes(f.type) ? 3 : 1}
                  placeholder={f.type === 'string' ? '常量文本，可留空' : '输入 ' + f.type + ' 类型的 JSON 值'}
                  value={typeof f.value === 'string' ? f.value : JSON.stringify(f.value) ?? ''}
                  onChange={e => replace(i, { ...f, value: e.target.value })} />}
          </div>}
        </div>
      })}
    </NodeSettingsSection>
  )
}
