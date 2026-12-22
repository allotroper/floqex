import { useRef, useState } from 'react'
import { ArrowRight, Bot, Check, SlidersHorizontal, Unlink, Workflow } from 'lucide-react'
import type { HarnessDraft, LinkTrigger, WorkflowSpec } from '@/api/harness'
import Checkbox from '@/components/Checkbox'
import { connectNodes, setLinkTrigger } from './boardActions'
import { bindingKey, graphLayout, type GraphNode, type Link } from './graphLayout'
import { nodeName } from './GraphNodeCard'
import { lookup, newBinding, updateBindings } from './workflowBindings'
import { WorkflowForm } from './WorkflowForm'
import type { NodeEdit } from './WorkflowNodeInspector'
import './connection-dialog.css'

export type Connection = {
  source: GraphNode
  target: GraphNode
  link?: Link
}

type Props = Connection & {
  draft: HarnessDraft
  specs: WorkflowSpec[]
  close: () => void
  disconnect: (link: Link) => void
  apply: (next: HarnessDraft, inspect?: NodeEdit) => void
}

function Endpoint({ node }: { node: GraphNode }) {
  const Icon = node.binding ? Workflow : Bot
  return <span title={nodeName(node)}><Icon size={16} aria-hidden /><b>{nodeName(node)}</b></span>
}

export default function ConnectionDialog({ source, target, link, draft, specs, close, disconnect, apply }: Props) {
  const from = source.key
  const to = target.key
  const role = source.role!
  const binding = target.binding
  const pending = draft.pending_workflows?.find(chain => chain.workflows[0]?.id === binding?.id)
  const standalone = target.target.stage === 'tools'
  const joining = standalone && !link
  const entry = link?.trigger ?? pending?.trigger ?? (binding && !joining ? 'sequence' : 'on_demand')
  const shared = standalone && !joining && (binding?.role_ids?.length ?? 0) > 1
  const original = link?.description ?? pending?.description ?? (!link ? binding?.description : undefined) ?? ''
  const [trigger, setTrigger] = useState<LinkTrigger>(entry)
  const [description, setDescription] = useState(original)
  const [independent, setIndependent] = useState(false)
  const [error, setError] = useState('')
  const submitted = useRef(false)
  const chain = target.target.stage === 'handoff' || pending?.to || (pending?.workflows.length ?? 0) > 1
    || !!binding && !standalone && !!binding.mode && binding.mode !== 'replace'
  const needsTarget = !!pending && !pending.to && chain
  const canInspect = !!binding && (target.pending || standalone || target.target.stage === 'handoff')
  const sharedOnly = shared && !independent

  function confirm(inspect = false) {
    if (submitted.current) return
    let base = draft
    let key = to
    if (independent && shared && binding) {
      const spec = lookup(specs, binding)
      if (!spec) return setError('此版本不可用，请先在节点设置中更新版本。')
      const copy = newBinding('tools', spec, binding)
      base = updateBindings(draft, role, 'tools', [...role.workflows?.tools ?? [], copy])
      key = bindingKey(copy.id)
    }
    const note = !link && !pending?.description && trigger === 'sequence' && description === original
      ? '' : description.trim()
    const unchanged = link && trigger === entry && note === original && !independent
    const result = unchanged ? { draft } : link
      ? setLinkTrigger(base, from, key, trigger, note, specs)
      : connectNodes(base, from, key, specs, trigger, note)
    if ('error' in result) return setError(result.error)
    let edit: NodeEdit | undefined
    if (inspect) {
      const node = graphLayout(result.draft).nodes.find(n => n.key === (result.createdKey ?? key))
      if (!node?.binding) return setError('找不到工作流节点，请重新连接。')
      edit = { bindingId: node.binding.id, roleId: node.target.roleId, from: node.target.from,
        stage: node.target.stage ?? 'handoff', pending: node.pending }
    }
    submitted.current = true
    close()
    if (result.draft !== draft || edit) apply(result.draft, edit)
  }

  return <WorkflowForm title={link ? '连线设置' : '选择执行方式'} close={close} submit={() => confirm()}
    action={link ? '应用设置' : '确认连接'}
    footerStart={link && <button className="hc-disconnect" type="button" onClick={() => { close(); disconnect(link) }}>
      <Unlink size={15} aria-hidden />断开连线
    </button>}>
    <div className="hc-link">
      <div className="hc-endpoints"><Endpoint node={source} /><ArrowRight size={17} aria-hidden /><Endpoint node={target} /></div>
      {shared && <div className="hc-shared">
        <Checkbox label={'为「' + (role.name || role.id) + '」转为独立节点'} checked={independent}
          onChange={value => { setIndependent(value); setError(''); if (!value) setTrigger('on_demand') }} />
        <small>{independent ? '复制当前版本和参数，其他角色继续使用原节点。' :
          '此工作流由 ' + binding?.role_ids?.length + ' 个角色共享。修改调用说明或参数会影响所有已连接的角色。'}</small>
      </div>}
      <div className="hc-options" role="group" aria-label="执行方式">
        {(['sequence', 'on_demand'] as const).map(value => {
          const auto = value === 'sequence'
          const name = auto ? '依次执行' : '按需调用'
          const selected = trigger === value
          const hint = auto ? sharedOnly ? '共享节点仅按需调用。转为独立节点后可切换。'
            : joining ? '为当前角色复制独立节点，保留版本和参数。请继续连接下游节点。'
            : binding && (!chain || needsTarget) ? '角色输出后自动运行。请继续连接下游节点。'
            : '角色输出后自动执行，完成后将结果返回上游。'
            : joining ? '与已连接的角色共享此工作流、参数和调用说明。结果返回给调用者。'
            : !binding ? '由上游角色决定何时委派，收到结果后继续处理。'
            : chain ? '由上游角色决定是否启动分支。启动后，各节点依次执行。'
            : '角色按需传参调用工作流。没有下游时，结果直接返回给调用者。'
          return <button type="button" key={value} aria-label={name} aria-pressed={selected} data-trigger={value}
            disabled={auto && sharedOnly} onClick={() => { setTrigger(value); setError('') }}>
            <span className="hc-line" aria-hidden /><span><strong>{name}</strong><small>{hint}</small></span>
            <i>{selected && <Check size={13} strokeWidth={3} aria-hidden />}</i>
          </button>
        })}
      </div>
      {trigger === 'on_demand' && !joining && <label className="hw-field hc-note">
        <span>调用说明 <small>选填</small></span>
        <textarea rows={2} maxLength={4096} value={description} onChange={e => { setDescription(e.target.value); setError('') }}
          placeholder="描述何时调用，如需核实人物经历，先查知识库。" />
      </label>}
      {canInspect && <button type="button" className="hc-parameters" onClick={() => confirm(true)}>
        <SlidersHorizontal size={15} aria-hidden />{link ? '应用并配置参数' : '连接并配置参数'}
        <ArrowRight size={14} aria-hidden />
      </button>}
      {error && <div className="hw-error" role="alert">{error}</div>}
    </div>
  </WorkflowForm>
}
