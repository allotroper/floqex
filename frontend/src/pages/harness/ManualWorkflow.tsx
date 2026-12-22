import { useCallback, useState } from 'react'
import { Workflow, X } from 'lucide-react'
import type { ManualWorkflow, WorkflowChoice } from '@/api/harness'
import { canonical } from '@/api/workflowValue'
import Select from '@/components/Select'
import { fieldTypes, manualChoice, manualModes } from './workflowBindings'
import { ValueInput, WorkflowForm } from './WorkflowForm'

export function useManualWorkflow(items: ManualWorkflow[]) {
  const [picked, setPicked] = useState<{ choice: WorkflowChoice; schema: string }>()
  const [editing, setEditing] = useState<string>()
  // A menu refresh may retain the same binding ID but revoke a previously
  // allowed mode or replace fields. Require a fresh selection in that case.
  const choice = picked?.choice
  const current = items.find(item => item.binding_id === choice?.binding_id &&
    JSON.stringify(canonical(item)) === picked?.schema)
  function setChoice(item: ManualWorkflow, choice: WorkflowChoice) {
    setPicked({ choice, schema: JSON.stringify(canonical(item)) })
  }
  const reset = useCallback(() => {
    setPicked(undefined)
    setEditing(undefined)
  }, [])
  return { items, choice, setChoice, current, editing, setEditing, reset }
}

type State = ReturnType<typeof useManualWorkflow>

export function WorkflowShortcut({ state, search, close }: { state: State; search: string; close: () => void }) {
  const matches = state.items.filter(item => (item.name + ' ' + (item.description || '')).toLowerCase().includes(search))
  if (!matches.length) return null
  return <section className="hw-shortcuts">
    <strong>工作流</strong>
    {matches.map(item => <button key={item.binding_id} type="button" onClick={() => { close(); state.setEditing(item.binding_id) }}>
      <Workflow size={15} aria-hidden /><span>{item.name}</span><small>{manualModes[item.mode]}</small>
    </button>)}
  </section>
}

export default function ManualPicker({ state, disabled, beforeOpen }: { state: State; disabled: boolean; beforeOpen?: () => void }) {
  const { current, items, choice, editing, setEditing, reset } = state
  if (!items.length && !choice) return null
  return <div className="hw-picker">
    <button type="button" disabled={disabled || !items.length} aria-haspopup="dialog" aria-pressed={!!choice}
      onClick={() => { beforeOpen?.(); setEditing(current?.binding_id ?? '') }} title={current?.name || '选择本次工作流'}>
      <Workflow size={15} aria-hidden /><span>{choice ? current?.name || '请重新选择工作流' : '工作流'}</span>
      {choice && current && <small>{choice.mode === 'direct' ? '直接返回' : '交给智能体'}</small>}
    </button>
    {choice && <button type="button" aria-label="本次不使用工作流" title="本次不使用工作流" onClick={reset} disabled={disabled}>
      <X size={14} aria-hidden /></button>}
    {editing !== undefined && !disabled && <ManualForm key={editing} state={state} />}
  </div>
}

function ManualForm({ state }: { state: State }) {
  const { items, choice, editing, setEditing, setChoice } = state
  const item = items.find(row => row.binding_id === editing)
  const original = state.current && choice?.binding_id === editing ? choice : undefined
  const [mode, setMode] = useState(original?.mode ?? item?.mode ?? 'agent')
  const [values, setValues] = useState(() => new Map(Object.entries(original?.inputs ?? {}).map(([key, value]) =>
    [key, typeof value === 'string' ? value : JSON.stringify(value)])))
  const [error, setError] = useState('')
  function submit() {
    if (!item) return setError('请选择工作流')
    try {
      setChoice(item, manualChoice(item, mode, values))
      setEditing(undefined)
    } catch (e) { setError((e as Error).message) }
  }
  return <WorkflowForm title="本次任务的工作流" close={() => setEditing(undefined)} submit={submit} error={error} action="选用">
    <div className="hw-field">
      <label htmlFor="hw-manual">工作流</label>
      <Select id="hw-manual" aria-label="工作流" placeholder="选择已开放的工作流" value={editing ?? ''}
        options={items.map(row => ({ value: row.binding_id, label: row.name }))} onChange={setEditing} />
      {item?.description && <small>{item.description}</small>}
    </div>
    {item && <>
      <div className="hw-field">
        <label htmlFor="hw-mode">处理方式</label>
        <Select id="hw-mode" aria-label="处理方式" disabled={!item.allow_switch}
          value={mode} options={Object.entries(manualModes).map(([value, label]) => ({ value, label }))}
          onChange={value => setMode(value as WorkflowChoice['mode'])} />
        <small>{mode === 'direct' ? '跳过智能体和个人技能，仍执行交付路径上的工作流。' : '将工作流结果交给主智能体继续处理。'}</small>
      </div>
      {item.inputs?.map(field => {
        const required = field.required && !field.has_default
        return <div key={field.name} className="hw-field">
          <div>{field.name} · {fieldTypes[field.type]} <small>{required ? '必填' : values.has(field.name) ?
            (values.get(field.name) === '' && field.type === 'string' ? '传入空文本' : '已填写') : field.has_default ? '使用默认值' : '选填'}</small></div>
          <ValueInput field={field} value={values.get(field.name)} optional={!required} change={value => {
            const next = new Map(values)
            if (value === undefined) next.delete(field.name)
            else next.set(field.name, value)
            setValues(next)
            setError('')
          }} />
        </div>
      })}
    </>}
  </WorkflowForm>
}
