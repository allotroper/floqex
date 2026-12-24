import { useId, useState } from 'react'
import { AlertCircle, ArrowDownToLine, Braces, Check, CodeXml } from 'lucide-react'
import type { WorkflowField, WorkflowInput, NodeStage } from '@/api/harness'
import Checkbox from '@/components/Checkbox'
import Select from '@/components/Select'
import Section from './SettingsSection'
import { ValueInput } from './WorkflowForm'
import { fieldTypes } from './workflowBindings'
import type { ParameterPlan } from './workflowInputPlan'
import './workflow-arguments.css'

type Props = {
  plan: ParameterPlan
  onImages?: (enabled: boolean) => void
  onDocuments?: (enabled: boolean) => void
  stage: NodeStage
  onDemand?: boolean
  submitted: boolean
  map: (name: string, input?: WorkflowInput) => void
  changeConstant: (field: WorkflowField, raw?: string) => void
}

const samples = { string: '示例文本', int: 3, float: 0.5, bool: false, array: ['示例'], object: { key: '值' } }

export function ArgumentExample({ rows, handoff, onDemand }: Pick<ParameterPlan, 'rows'> & { handoff: boolean; onDemand?: boolean }) {
  const [expanded, setExpanded] = useState(false)
  const args = rows.filter(row => row.toolArgument)
  const example = Object.fromEntries(args.map(({ field }) => [field.name, samples[field.type]]))
  if (handoff && !onDemand && !args.length) return null
  const json = handoff ? JSON.stringify({ task: onDemand ? '委派任务正文' : '角色输出正文', inputs: example }, null, 2)
    : JSON.stringify(example, null, args.length > 1 ? 2 : undefined)
  const title = handoff && !onDemand ? '上游角色输出示例' : '调用参数示例'
  const summary = args.length + ' 项，' + args.filter(row => row.argumentRequired || row.sharedHint).length + ' 项必填'
  return <Section title={title} icon={CodeXml} summary={summary} open={expanded} keepMounted toggle={() => setExpanded(!expanded)}>
    <div className="hw-argument-example">
      <pre><code>{json}</code></pre>
      <small>{handoff && onDemand ? '仅在调用这条分支时传参，同一分支中的同名参数共用一个值。'
        : handoff ? '上游角色按参数说明填写，同名字段共用一个值。'
        : args.length ? '调用时缺少必填参数，工作流不会执行。'
        : '智能体可直接调用。选择「由智能体提供」可添加调用参数。'}</small>
    </div>
  </Section>
}

function Parameter({ row, stage, onDemand, submitted, map, changeConstant }: Omit<Props, 'plan'> & {
  row: ParameterPlan['rows'][number]
}) {
  const id = useId()
  const { field, input, body, required, toolArgument, argumentRequired, locked, options, raw, source,
    steps, selected, issue, stale } = row
  const { name, type } = field
  const error = (submitted || stale) && issue
  const initialText = onDemand ? '本次委派的任务正文' : '上游角色的输出正文'
  const bodyHint = stage === 'handoff' && source === 'current' ? '初始值为' + initialText + '。前序节点替换正文后，使用替换后的内容。'
    : stage === 'handoff' && source === 'task' ? '始终传入' + initialText + '。'
    : locked ? '校验和审核始终使用当前正文。'
    : source === 'current' ? stage === 'post' ? '传入当前待交付的答复。' : '前序步骤替换过正文时，使用替换后的内容。'
    : source === 'task' ? '传入本次任务最初的文本。'
    : source === 'argument' && stage === 'manual' ? '调用时必须由用户提供正文。' : ''
  return <div className="hw-field hw-parameter" role="group" aria-label={body ? '内置正文' : name}
    aria-invalid={!!error} aria-describedby={error ? id + '-issue' : undefined}>
    <div className="hw-parameter-name">
      {body && <ArrowDownToLine size={15} aria-hidden />}
      <label htmlFor={id}>{body && '任务正文 '}<code>{name}</code></label>
      <span>{fieldTypes[type]}</span>
      {toolArgument ? <Checkbox label={stage === 'handoff' && !onDemand ? '上游必填' : '调用时必填'} checked={argumentRequired} disabled={body || required}
        onChange={checked => map(name, { ...input, source: 'argument', required: checked || undefined })} />
        : <small data-required={required}>{body ? '内置' : required ? '必填' : field.has_default ? '有默认值' : '选填'}</small>}
    </div>
    <div className="hw-source-row">
      <label htmlFor={id}>取值来源</label>
      <Select id={id} aria-label={name + ' 的来源'} value={source} disabled={locked && source === 'current'}
        placeholder={!source ? '请选择来源' : '请重新选择来源'}
        options={locked ? options.filter(o => o.value === 'current') : options}
        onChange={value => {
          if (value !== source) map(name, value ? { source: value as WorkflowInput['source'] } : undefined)
        }} />
    </div>
    {toolArgument && <div className="hw-source-row">
      <label htmlFor={id + '-description'}>参数说明</label>
      <textarea id={id + '-description'} className="hw-argument-description" aria-label={name + ' 的参数说明'}
        rows={2} maxLength={512} placeholder="告诉智能体要提取什么、按什么格式填写" value={input?.description ?? ''}
        onChange={event => map(name, { ...input, source: 'argument', description: event.target.value || undefined })} />
    </div>}
    {source === 'step' && <div className="hw-source-row">
      <label htmlFor={id + '-output'}>输出字段</label>
      <Select id={id + '-output'} aria-label={name + ' 的前序输出'} value={selected?.value ?? ''}
        options={steps} disabled={!steps.length} placeholder={steps.length ? '选择步骤和字段' : '没有类型匹配的前序输出'}
        onChange={value => map(name, steps.find(step => step.value === value)!.input)} />
    </div>}
    {source === 'constant' && <div className="hw-source-row">
      <label htmlFor={id + '-value'}>参数值</label>
      <ValueInput id={id + '-value'} field={field} value={raw} change={value => changeConstant(field, value)} />
    </div>}
    {error ? <small className="hw-param-error" id={id + '-issue'}>{issue}</small>
      : row.sharedHint ? <small>{row.sharedHint}</small>
      : body ? bodyHint && <small>{bodyHint}</small>
      : source === 'current' && <small>整段正文会传给此参数，不会自动拆分字段。</small>}
  </div>
}

export default function WorkflowInputMapping({ plan, ...props }: Props) {
  const [body, ...custom] = plan.rows
  const required = custom.filter(row => row.required)
  const ready = required.filter(row => !row.issue).length
  return <div className="hw-parameters">
    {plan.obsolete.length > 0 && <div className="hw-obsolete" role="alert">
      <strong><AlertCircle size={15} aria-hidden />当前版本已移除以下参数</strong>
      {plan.obsolete.map(name => <div key={name}><code>{name}</code>
        <button type="button" className="he-link" aria-label={'移除失效的「' + name + '」映射'}
          onClick={() => props.map(name)}>移除映射</button></div>)}
    </div>}
    <Parameter row={body} {...props} />
    {(plan.images.allowed || plan.images.selected) && <div className="hw-field">
      <Checkbox label="转交本轮图片" checked={plan.images.selected}
        onChange={enabled => props.onImages?.(enabled)} />
      {plan.images.allowed ? <small>只转交当前任务获准使用的图片，按用户发送顺序传给工作流。</small> :
        <small className="hw-param-error" role="alert">此版本未接收图片，请改选工作流版本或关闭转交。</small>}
    </div>}
    {(plan.documents.allowed || plan.documents.selected) && <div className="hw-field">
      <Checkbox label="转交本轮文档文字（仅广场）" checked={plan.documents.selected}
        onChange={enabled => props.onDocuments?.(enabled)} />
      {plan.documents.allowed ? <small>只转交本轮文档提取的文字，按用户发送顺序传给工作流。</small> :
        <small className="hw-param-error" role="alert">此版本未接收文档，请改选工作流版本或关闭转交。</small>}
    </div>}
    {custom.length > 0 && <>
      <div className="hw-custom-title">
        <Braces size={16} aria-hidden /><strong>自定义参数</strong><span>{custom.length}</span>
        {!!required.length && <small aria-live="polite" data-ready={ready === required.length}>
          {ready === required.length && <Check size={13} aria-hidden />}已配置 {ready}/{required.length} 个必填项
        </small>}
      </div>
      {props.stage === 'manual' && <small>只有选择「由用户填写」的参数会出现在对话表单中。</small>}
      <div className="hw-custom-fields">
        {custom.map(row => <Parameter key={row.field.name} row={row} {...props} />)}
      </div>
    </>}
  </div>
}
