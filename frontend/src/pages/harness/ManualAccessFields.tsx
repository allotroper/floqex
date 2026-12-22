import type { ReactNode } from 'react'
import type { HarnessDraft, WorkflowBinding } from '@/api/harness'
import Checkbox from '@/components/Checkbox'
import Select from '@/components/Select'
import { manualModes, preceding, reusableSteps } from './workflowBindings'

export default function ManualAccessFields({ draft, item, update, children }: {
  draft: HarnessDraft
  item: WorkflowBinding
  update: (patch: Partial<WorkflowBinding>) => void
  children?: ReactNode
}) {
  const prior = preceding(draft, undefined, 'manual', item.id)
  const reuse = reusableSteps(draft, item)
  const locked = item.mode === 'direct' && !item.allow_switch
  return <div className="hw-field hw-chat-options">
    <div className="hw-field">
      <label htmlFor="hw-chat-mode">默认处理方式</label>
      <Select id="hw-chat-mode" aria-label="默认处理方式" value={item.mode ?? 'agent'}
        options={Object.entries(manualModes).map(([value, label]) => ({ value, label }))}
        onChange={mode => update({ mode, optional: mode === 'direct' && !item.allow_switch ? false : item.optional })} />
      <small>{item.mode === 'direct' ? '直接返回工作流结果，跳过智能体推理，仍执行最终结果处理。'
        : '智能体将工作流结果作为参考，再回复用户。'}</small>
    </div>
    <Checkbox label="允许用户切换处理方式" checked={!!item.allow_switch}
      onChange={allow_switch => update({ allow_switch, optional: item.mode === 'direct' && !allow_switch ? false : item.optional })} />
    {children}
    <details className="hw-chat-more">
      <summary>更多手动调用设置</summary>
      <div className="hw-field">
        {item.source_binding_id && <label className="hw-field">对话中显示的名称
          <input value={item.name ?? ''} maxLength={128} onChange={e => update({ name: e.target.value })} />
        </label>}
        <label className="hw-field">对话中显示的说明
          <textarea value={item.description ?? ''} maxLength={4096} rows={2} onChange={e => update({ description: e.target.value })} />
        </label>
        <Checkbox label="手动调用失败时停止任务" checked={!item.optional} disabled={locked}
          onChange={v => update({ optional: !v })} />
        <small>直接返回时工作流始终必需。交给智能体处理时，可选工作流失败后会标明缺失项。</small>
        <label htmlFor="hw-reuse">复用上游结果</label>
        <Select id="hw-reuse" aria-label="复用上游结果" value={item.reuse_from || ''} placeholder="无可复用的上游步骤"
          options={[{ value: '', label: '独立执行' }, ...reuse.map(row => ({
            value: row.id, label: (prior.indexOf(row) + 1) + '. ' + row.name,
          }))]} onChange={value => update({ reuse_from: value || undefined })} />
        <small>仅复用同一任务中版本和输入都相同的成功结果。</small>
        {!item.reuse_from && prior.some(row => row.app_id === item.app_id) &&
          <small>上游节点已绑定此工作流，独立执行会再次调用。</small>}
      </div>
    </details>
  </div>
}
