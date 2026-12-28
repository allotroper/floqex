import { acceptsFiles, forwardsFiles, receivesFiles } from '@/api/harness'
import { canonical, parseValue } from '@/api/workflowValue'
export { fieldTypes, parseValue } from '@/api/workflowValue'
import type {
  Delegation, HarnessDraft, LinkTrigger, ManualWorkflow, NodeStage, Role, WorkflowBinding, WorkflowChoice, WorkflowField, WorkflowInput,
  WorkflowSet, WorkflowSpec, WorkflowStage,
} from '@/api/harness'

const stages: WorkflowStage[] = ['pre', 'post', 'tools', 'manual']
// Older snapshots inferred the trigger from the presence of workflow steps.
export function linkTrigger(edge: Pick<Delegation, 'trigger' | 'workflows'>): LinkTrigger {
  return edge.trigger ?? (edge.workflows?.length ? 'sequence' : 'on_demand')
}
export const textField: WorkflowField = { name: 'text', type: 'string', has_default: true }
export const manualModes = { agent: '交给智能体处理', direct: '直接返回结果' }
export const modes = {
  pre: { context: '补充上下文', replace: '替换任务', reference: '仅供后续引用', validate: '校验任务' },
  post: { replace: '替换结果', append: '追加内容', review: '审核结果', keep: '保留原结果' },
  manual: manualModes,
  handoff: { validate: '校验通过后继续', replace: '用返回正文替换输入', context: '补充下游上下文', reference: '保留结果供后续节点引用' },
  tools: {},
}

export function lookup(specs: WorkflowSpec[], binding: WorkflowBinding) {
  return specs.find(spec => spec.app_id === binding.app_id &&
    (binding.follow_latest ? spec.current : spec.version_id === binding.version_id))
}

export function newBinding(stage: NodeStage, spec: WorkflowSpec, shared?: WorkflowBinding): WorkflowBinding {
  const id = 'wf_' + Array.from(crypto.getRandomValues(new Uint8Array(10)), b => b.toString(16).padStart(2, '0')).join('')
  if (stage === 'tools' && shared) return { ...shared, id, node_id: undefined, role_ids: undefined }
  const checks = stage === 'handoff' && spec.outputs?.some(f => f.type === 'bool')
  return {
    id, app_id: spec.app_id, follow_latest: true, name: spec.name, description: spec.description,
    mode: stage === 'handoff' && !checks ? 'replace' : Object.keys(modes[stage])[0],
    passed_field: checks ? spec.outputs?.find(f => f.name === 'passed' && f.type === 'bool')?.name : undefined,
    inputs: stage === 'tools' || stage === 'manual' || stage === 'handoff'
      ? Object.fromEntries((spec.inputs ?? []).map(field => [field.name, { source: 'argument' }])) : {},
  }
}

export function withoutShared(set: WorkflowSet | undefined, roleId: string, appId?: string): WorkflowSet | undefined {
  if (!set?.tools) return set
  return { ...set, tools: set.tools.flatMap(row => {
    if ((appId && row.app_id !== appId) || !row.role_ids?.includes(roleId)) return [row]
    const role_ids = row.role_ids.filter(id => id !== roleId)
    return role_ids.length ? [{ ...row, role_ids }] : []
  }) }
}

export function clearRoleBindings(role: Role, set?: WorkflowSet): Partial<Role> {
  if (!role.workflows && !set?.tools?.some(row => row.role_ids?.includes(role.id))) return {}
  return { workflows: { pre: [], post: [], tools: [] } }
}

export function updateBindings(draft: HarnessDraft, role: Role | undefined, stage: WorkflowStage, list: WorkflowBinding[]): HarnessDraft {
  const owner = role ?? draft
  const workflows = { ...owner.workflows, [stage]: list }
  if (!role) return { ...draft, workflows }
  // Converting a grant must update both owners in the same edit. Removing an
  // independent binding never restores an older shared grant.
  let shared = draft.workflows
  if (stage === 'tools') for (const row of list) shared = withoutShared(shared, role.id, row.app_id)
  const updated = { ...role, workflows }
  return role.id === draft.root_role.id ? { ...draft, workflows: shared, root_role: updated } :
    { ...draft, workflows: shared, roles: draft.roles.map(r => r.id === role.id ? updated : r) }
}

// Step IDs are stable through reordering. Restrict references to steps that
// have actually finished in this assignment, never a sibling's last result.
export function preceding(draft: HarnessDraft, role: Role | undefined, stage: WorkflowStage, id: string) {
  const set = (role ?? draft).workflows
  const earlier = (list: WorkflowBinding[] = []) => {
    const end = list.findIndex(row => row.id === id)
    return end < 0 ? list : list.slice(0, end)
  }
  const root = draft.root_role.workflows
  if (!role && stage === 'tools') return []
  const result = role?.id === 'root' ? [...(draft.workflows?.pre ?? [])] : []
  if (stage === 'pre') return [...result, ...earlier(set?.pre)]
  result.push(...(set?.pre ?? []))
  if (!role) {
    result.push(...(root?.pre ?? []))
    if (stage === 'post') result.push(...(root?.post ?? []))
  }
  if (stage === 'post') result.push(...earlier(set?.post))
  return result
}

export function reusableSteps(draft: HarnessDraft, binding: WorkflowBinding) {
  return preceding(draft, undefined, 'manual', binding.id).filter(row => row.app_id === binding.app_id &&
    !!row.follow_latest === !!binding.follow_latest && row.version_id === binding.version_id)
}

export function updateHandoff(draft: HarnessDraft, edge: Delegation, workflows: WorkflowBinding[]): HarnessDraft {
  return { ...draft, delegations: draft.delegations.map(e =>
    e.from === edge.from && e.to === edge.to ? { ...e, workflows } : e) }
}

// Each connection has its own ordered results, even when two parents share a child.
export function brokenHandoff(rows: WorkflowBinding[]) {
  const seen = new Set<string>()
  for (const row of rows) {
    if (Object.values(row.inputs ?? {}).some(input => input.source === 'step' && !seen.has(input.step_id ?? ''))) {
      return '「' + (row.name || row.id) + '」引用的前序节点已移除或顺序有误，请先调整输入映射'
    }
    seen.add(row.id)
  }
  return ''
}

export function brokenReference(draft: HarnessDraft) {
  for (const edge of draft.delegations) {
    const issue = brokenHandoff(edge.workflows ?? [])
    if (issue) return issue
  }
  for (const role of [undefined, draft.root_role, ...draft.roles]) {
    for (const stage of stages) {
      for (const row of (role ?? draft).workflows?.[stage] ?? []) {
        const prior = preceding(draft, role, stage, row.id)
        if (Object.values(row.inputs ?? {}).some(input => input.source === 'step' && !prior.some(step => step.id === input.step_id)) ||
          (row.reuse_from && !reusableSteps(draft, row).some(step => step.id === row.reuse_from))) {
          return '请检查「' + (role?.name || 'Agent') + '」中「' + (row.name || row.id) + '」引用的步骤、顺序和版本'
        }
      }
    }
  }
  return ''
}

function comparableRows(rows: WorkflowBinding[] = []) {
  return rows.map(({ forward_documents, ...row }) => ({
    ...row, node_id: row.source_binding_id ? undefined : row.node_id || row.id,
    forward_images: !!row.forward_images, forward_files: forwardsFiles({ ...row, forward_documents }),
    follow_latest: !!row.follow_latest, optional: !!row.optional, allow_switch: !!row.allow_switch,
    role_ids: [...(row.role_ids ?? [])].sort(), inputs: row.inputs ?? {},
    name: row.name || '', description: row.description || '', mode: row.mode || '',
    passed_field: row.passed_field || '', reason_field: row.reason_field || '', reuse_from: row.reuse_from || '', source_binding_id: row.source_binding_id || '',
  }))
}

export function sameWorkflowBindings(before: HarnessDraft, after: HarnessDraft) {
  if (!!before.end_detached !== !!after.end_detached) return false
  const equal = (a: unknown, b: unknown) => JSON.stringify(canonical(a)) === JSON.stringify(canonical(b))
  function compare(a?: WorkflowSet, b?: WorkflowSet) {
    return stages.every(stage => equal(comparableRows(a?.[stage]), comparableRows(b?.[stage])))
  }
  // Fixed branches are joined in connection order, regardless of finish order.
  const connections = (draft: HarnessDraft) => draft.delegations.map(edge =>
    [edge.from, edge.to, edge.trigger ?? '', edge.description ?? '', comparableRows(edge.workflows)])
  if (!equal(connections(before), connections(after))) return false
  const pending = (draft: HarnessDraft) => (draft.pending_workflows ?? []).map(chain =>
    [chain.from || '', chain.to || '', chain.trigger ?? '', chain.description ?? '', comparableRows(chain.workflows)])
  if (!equal(pending(before), pending(after))) return false
  const saved = [after.root_role, ...after.roles]
  return saved.length === before.roles.length + 1 && compare(before.workflows, after.workflows) &&
    [before.root_role, ...before.roles].every(role => {
      const match = saved.find(item => item.id === role.id)
      return !!match && compare(role.workflows, match.workflows)
    })
}

export function draftAcceptsImages(draft: HarnessDraft) {
  return draftAcceptsAttachment(draft, role => role.receive_images === true, row => row.forward_images === true)
}

export function draftAcceptsFiles(draft: HarnessDraft) {
  return draftAcceptsAttachment(draft, receivesFiles, forwardsFiles)
}

function draftAcceptsAttachment(draft: HarnessDraft, receives: (role: Role) => boolean, forwards: (row: WorkflowBinding) => boolean) {
  const roles = [draft.root_role, ...draft.roles]
  return roles.some(receives) ||
    [draft, ...roles].some(owner =>
      stages.some(stage => stage !== 'manual' && owner.workflows?.[stage]?.some(forwards))) ||
    draft.delegations.some(edge => edge.workflows?.some(forwards)) ||
    !!draft.pending_workflows?.some(chain => chain.workflows.some(forwards))
}

export function manualMenu(set: WorkflowSet | undefined, specs: WorkflowSpec[]): ManualWorkflow[] {
  return (set?.manual ?? []).flatMap(row => {
    const spec = lookup(specs, row)
    if (!spec) return []
    const fields = [{ ...textField, required: true, has_default: false }, ...spec.inputs ?? []]
    return [{
      ...(row.forward_images && { accepts_images: true }),
      ...(forwardsFiles(row) && acceptsFiles(spec) && { accepts_files: true, file_limits: spec.file_limits }),
      binding_id: row.id, name: row.name || spec.name, description: row.description || spec.description,
      mode: row.mode === 'direct' ? 'direct' : 'agent', allow_switch: row.allow_switch,
      inputs: fields.filter(field => row.inputs?.[field.name]?.source === 'argument'),
    }]
  })
}

export function manualChoice(item: ManualWorkflow, mode: WorkflowChoice['mode'], values: Map<string, string>): WorkflowChoice {
  const inputs = new Map<string, unknown>()
  for (const field of item.inputs ?? []) {
    const value = values.get(field.name)
    if (value !== undefined) inputs.set(field.name, parseValue(field, value))
    else if (field.required && !field.has_default) throw new Error('请填写「' + field.name + '」')
  }
  return { binding_id: item.binding_id, mode: item.allow_switch ? mode : item.mode, inputs: Object.fromEntries(inputs) }
}

export function stepOptions(steps: WorkflowBinding[], specs: WorkflowSpec[], field: WorkflowField) {
  return steps.flatMap((row, index) => {
    const spec = lookup(specs, row)
    if (!spec) return []
    return [{ name: '', type: 'string' }, ...spec.outputs ?? []]
      .filter(output => output.type === field.type || output.type === 'int' && field.type === 'float')
      .map(output => ({
        value: row.id + ':' + output.name,
        label: (index + 1) + '. ' + (row.name || spec.name) + ' · ' + (output.name || '正文'),
        input: { source: 'step', step_id: row.id, field: output.name || undefined } as WorkflowInput,
      }))
  })
}
