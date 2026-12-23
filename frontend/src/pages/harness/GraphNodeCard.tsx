import { Bot, CircleStop, Link2, Play, ShieldCheck, UserRound, Workflow } from 'lucide-react'
import type { HarnessDraft, HarnessRun, WorkflowSpec } from '@/api/harness'
import type { GraphNode } from './graphLayout'
import { graphRun, graphStatusLabels } from './graphRun'
import NodeID from './NodeID'
import { linkTrigger, lookup, modes } from './workflowBindings'

export function nodeName(n: GraphNode) {
  if (n.binding) return n.binding.name || n.binding.id
  if (n.role) return n.role.name || '未命名角色'
  return n.key === 'start' ? '开始' : '结束'
}

function bindingLabel(n: GraphNode, draft: HarnessDraft) {
  if (n.pending) return '工作流'
  const { stage, roleId } = n.target
  if (stage === 'handoff') return '第 ' + n.sequence + ' 步'
  if (stage === 'manual') return '手动选择'
  if (stage === 'tools') {
    if (!roleId) return '共享工具 · ' + n.binding?.role_ids?.length + ' 个角色'
    return '工具调用 · ' + [draft.root_role, ...draft.roles].find(r => r.id === roleId)?.name
  }
  return '工作流'
}

export function GraphNodeCard({ node, draft, specs, run }: {
  node: GraphNode; draft: HarnessDraft; specs: WorkflowSpec[]; run?: HarnessRun
}) {
  const { role, binding, target } = node
  const info = run && graphRun(run, target)
  const title = nodeName(node)
  const checked = binding?.mode === 'validate' || binding?.mode === 'review'
  const Icon = checked ? ShieldCheck : binding ? Workflow : role ? role.app_id ? Link2 : role.id === 'root' ? Bot : UserRound :
    node.key === 'start' ? Play : CircleStop
  const execution = info && <span className="rg-state">
    {target.manualBindingId && info.steps.some(s => s.workflow?.phase === 'manual') && '手动 · '}
    {info.steps.some(s => s.workflow?.rejected) ? '未通过' : graphStatusLabels[info.status]}
    {info.steps.length > 1 ? ' ×' + info.steps.length : ''}
  </span>
  const icon = <span className="rg-icon"><Icon size={18} aria-hidden /></span>
  if (node.target.kind === 'start' || node.target.kind === 'end') {
    return <>{icon}<span className="rg-name">
      <strong>{title}</strong>
      <NodeID id={node.key} />
      {info && <small>{graphStatusLabels[info.status]}</small>}
      {!info && node.key === 'end' && draft.end_detached && <small className="rg-missing">待连接</small>}
    </span></>
  }
  if (!binding) {
    const detached = role && role.id !== 'root' && !draft.delegations.some(edge => edge.to === role.id)
    const handoff = role && draft.delegations.some(edge => edge.from === role.id && linkTrigger(edge) === 'sequence')
    const detail = role
      ? detached ? '待连接' : role.app_id ? '引用 · ' + (role.follow_latest ? '跟随最新' : '固定版本')
        : role.id === 'root' ? '接收用户任务' : role.required ? '必需角色' : '可选角色'
      : node.key === 'start' ? '用户输入' : '交付结果'
    return <>{icon}<span className="rg-name">
      <strong>{title}</strong>
      {role && <NodeID id={role.node_id || role.id} />}
      <small className={detached ? 'rg-missing' : ''}>{handoff && !detached && !run ? '输出后自动流转' : detail}</small>
    </span>{execution}</>
  }
  const spec = lookup(specs, binding)
  const label = bindingLabel(node, draft)
  const mode = target.stage && Object.entries(modes[target.stage]).find(([value]) => value === binding.mode)?.[1]
  const summaryMode = checked ? '通过后继续' : target.stage === 'handoff' && binding.mode === 'replace' ? '替换正文' : mode
  const tool = target.stage === 'tools'
  const params = Object.entries(binding.inputs ?? {})
    .filter(([name, input]) => tool ? input.source === 'argument' : name !== 'text')
    .map(([name]) => name)
  const summaryInput = params.join(' · ') || (tool ? '无' : '正文')
  const input = tool ? summaryInput : ['text', ...params].join(' · ')
  const output = checked ? binding.passed_field ?? '未选择' : ['正文', ...spec?.outputs?.map(f => f.name) ?? []].join(' · ')
  const version = binding.follow_latest ? '跟随最新' : '固定 ' + (binding.version_id || '当前版本')
  const shortVersion = binding.follow_latest ? '最新' : binding.version_id ?
    '固定 ' + (binding.version_id.length > 6 ? '…' + binding.version_id.slice(-4) : binding.version_id) : '固定'
  return <>
    <span className="rg-node-title">{icon}<strong>{title}</strong>
      {execution ?? <span className="rg-require" title={target.manualBindingId ? '已开放对话手动调用' : undefined}>
        {node.pending ? '待连接' : tool ? '按需' : binding.optional ? '可选' : '必需'}
        {target.manualBindingId && ' · 手动'}
      </span>}
    </span>
    <NodeID id={binding.node_id || binding.id} />
    <span className="rg-summary" title={[label, mode, version].filter(Boolean).join(' · ')}>
      <span>{label}</span>
      {summaryMode && <span>{summaryMode}</span>}
      <span className="rg-version">{shortVersion}</span>
    </span>
    <span className="rg-data" title={(tool ? '智能体传参 ' : '输入 ') + input + '　输出 ' + output + '　' + version}>
      <span><i>{tool ? '传参' : '入'}</i>{summaryInput}</span>
      <span><i>{checked ? '校验' : '出'}</i>{output}</span>
    </span>
  </>
}
