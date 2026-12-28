import { acceptsFiles, forwardsFiles, type WorkflowBinding, type WorkflowField, type WorkflowInput, type WorkflowSpec, type NodeStage } from '@/api/harness'
import type { SelectOption } from '@/components/Select'
import { fieldTypes, lookup, parseValue, stepOptions, textField } from './workflowBindings'

type Source = WorkflowInput['source'] | ''
export type ConstantDraft = { type: WorkflowField['type']; raw?: string }

function sources(field: WorkflowField, stage: NodeStage, required: boolean, hasSteps: boolean, onDemand: boolean) {
  const options: (SelectOption & { value: Source })[] = []
  if (field.name !== 'text' && !required) {
    options.push({ value: '', label: field.has_default ? '使用工作流默认值' : '不传入' })
  }
  if (stage === 'tools' || stage === 'handoff' || stage === 'manual') {
    options.push({ value: 'argument', label: stage === 'handoff' ? '由上游角色提供' : stage === 'tools' ? '由智能体提供' : '由用户填写' })
  }
  if (field.type === 'string') {
    options.push({ value: 'current', label: stage === 'handoff' ? '当前传递的正文' : '当前正文' },
      { value: 'task', label: stage === 'handoff' ? onDemand ? '原始委派正文' : '上游角色原始正文' : '原始任务' })
  }
  options.push({ value: 'constant', label: '固定值' },
    { value: 'step', label: hasSteps ? '前序步骤输出' : '前序步骤输出（暂无匹配）', disabled: !hasSteps })
  return options
}

function rawConstant(input?: WorkflowInput) {
  if (input?.source !== 'constant') return undefined
  return typeof input.value === 'string' ? input.value : JSON.stringify(input.value)
}

// Derive the editor and the payload from the same published schema. Keep
// untyped, in-progress text out of the draft until all fields pass validation.
export function workflowParameters(spec: WorkflowSpec, binding: WorkflowBinding, stage: NodeStage,
  prior: WorkflowBinding[], specs: WorkflowSpec[], constants: ReadonlyMap<string, ConstantDraft>,
  receivers: WorkflowBinding[] = [], onDemand = false) {
  const mapped = new Map(Object.entries(binding.inputs ?? {}))
  const fields = [textField, ...spec.inputs ?? []]
  const obsolete = [...mapped.keys()].filter(name => !fields.some(f => f.name === name))
  // Nodes receiving the same role output share a single typed value per key.
  const siblings = receivers.filter(row => row.id !== binding.id).map(row => ({ row, spec: lookup(specs, row) }))
  const rows = fields.map(field => {
    const name = field.name
    const body = name === 'text'
    const input = mapped.get(name)
    const source: Source = input?.source ?? (body ? 'current' : '')
    const required = !!field.required && !field.has_default
    const toolArgument = (stage === 'tools' || stage === 'handoff') && source === 'argument'
    const argumentRequired = toolArgument && (body || required || !!input?.required)
    const steps = stepOptions(prior, specs, field)
    const options = sources(field, stage, required, steps.length > 0, onDemand)
    const draft = constants.get(name)
    const raw = draft ? draft.raw : rawConstant(input)
    const changedType = draft ? draft.type !== field.type : input?.source === 'constant' && input.value !== undefined &&
      (field.type === 'string') !== (typeof input.value === 'string')
    const selected = steps.find(o => o.input.step_id === input?.step_id && (o.input.field ?? '') === (input?.field ?? ''))
    const locked = body && (binding.mode === 'review' || binding.mode === 'validate')
    let issue = ''
    let sharedHint = ''
    if (required && !source) issue = '请选择取值来源'
    else if (source === 'step' && !selected) {
      issue = input?.step_id ? '原步骤或字段已失效，请重新选择' : '请选择前序步骤的输出字段'
    } else if (!options.some(o => o.value === source) || (locked && source !== 'current')) {
      issue = '来源与当前参数不匹配，请重新选择'
    } else if (toolArgument) {
      for (const peer of siblings) {
        const mapping = peer.row.inputs?.[name]
        if (mapping?.source !== 'argument') continue
        const other = body ? textField : peer.spec?.inputs?.find(f => f.name === name)
        if (!other) continue
        const title = peer.row.name || peer.spec?.name || peer.row.id
        if (other.type !== field.type) {
          issue = '「' + title + '」已要求上游将同名参数作为' + fieldTypes[other.type] + '输出，请调整取值来源'
          break
        }
        if (!argumentRequired && (mapping.required || other.required && !other.has_default)) {
          sharedHint = '「' + title + '」已要求上游提供此字段，本节点将收到同一个值。'
        }
      }
      const description = input?.description?.trim()
      if (description && Array.from(description).length > 512) issue = '参数说明最多 512 个字符'
      else if (description?.includes('\0')) issue = '参数说明不能包含空字符'
      mapped.set(name, { source: 'argument', ...(description && { description }), ...(input?.required && { required: true }) })
    } else if (source === 'constant') {
      if (changedType) issue = '参数类型已变更，请重新填写' + fieldTypes[field.type]
      else if (raw === undefined) issue = '请填写固定值'
      else {
        try {
          mapped.set(name, { source: 'constant', value: parseValue(field, raw) })
        } catch (error) {
          issue = (error as Error).message
        }
      }
    }
    const stale = source === 'step' ? !!input?.step_id : source === 'constant'
      ? changedType || (!draft && input?.value !== undefined) : !!input
    return { field, input, body, required, toolArgument, argumentRequired, locked, source, options,
      raw: changedType ? undefined : raw, steps, selected, issue, stale, sharedHint }
  })
  const issues = rows.filter(row => row.issue)
  // Files use the caller's scoped turn, never an argument, fixed value or step result.
  const images = { allowed: spec.accepts_images === true, selected: binding.forward_images === true }
  const files = { allowed: acceptsFiles(spec), selected: forwardsFiles(binding) }
  return { rows, obsolete, issues, images, files, inputs: issues.length || obsolete.length ? undefined : Object.fromEntries(mapped) }
}

export type ParameterPlan = ReturnType<typeof workflowParameters>
