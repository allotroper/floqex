import type { HarnessDraft, PendingWorkflow, Role, WorkflowBinding } from '@/api/harness'
import { bindingKey, roleKey } from './graphLayout'
import { updateBindings } from './workflowBindings'

export type Change = { draft: HarnessDraft; createdKey?: string } | { error: string }
type Tool = { role?: Role; binding: WorkflowBinding; members: string[] }

export function findTool(draft: HarnessDraft, key: string): Tool | undefined {
  if (!key.startsWith('binding:')) return
  const matches = (row: WorkflowBinding) => bindingKey(row.id) === key
  const shared = draft.workflows?.tools?.find(matches)
  if (shared) return { binding: shared, members: shared.role_ids ?? [] }
  for (const role of [draft.root_role, ...draft.roles]) {
    const binding = role.workflows?.tools?.find(matches)
    if (binding) return { role, binding, members: [role.id] }
  }
}

export function replaceTool(draft: HarnessDraft, tool: Tool, next?: WorkflowBinding) {
  const list = (tool.role ?? draft).workflows?.tools ?? []
  return updateBindings(draft, tool.role, 'tools', list.flatMap(row =>
    row !== tool.binding ? [row] : next ? [next] : []))
}

function checkGrant(draft: HarnessDraft, role: Role, binding: WorkflowBinding, shared: boolean) {
  const own = role.workflows?.tools ?? []
  const team = draft.workflows?.tools?.filter(row => row.role_ids?.includes(role.id)) ?? []
  if (own.some(row => row.app_id === binding.app_id) ||
    shared && team.some(row => row.app_id === binding.app_id))
    return '该角色已按需调用此工作流，请先断开原连线'
  // A new local grant replaces this role's membership for the same app.
  if (own.length + team.filter(row => row.app_id !== binding.app_id).length >= 16)
    return '每个角色最多可按需调用 16 个工作流'
}

// Only a self-contained tool is runnable without a destination. Never
// reinterpret a cut validation chain as permission to skip its checks.
export function standalone(chain: PendingWorkflow) {
  const [row] = chain.workflows
  return chain.trigger === 'on_demand' && !chain.to && chain.workflows.length === 1 &&
    (!row.mode || row.mode === 'replace') && !row.passed_field && !row.reason_field &&
    !Object.values(row.inputs ?? {}).some(input => input.source === 'step')
}

export function grantTool(draft: HarnessDraft, role: Role, chain: PendingWorkflow): Change {
  const [row] = chain.workflows
  const error = checkGrant(draft, role, row, false)
  if (error) return { error }
  const tool = { ...row, mode: 'tool', description: chain.description ?? row.description }
  const list = [...role.workflows?.tools ?? [], tool]
  return { draft: updateBindings(draft, role, 'tools', list) }
}

export function shareTool(draft: HarnessDraft, role: Role, tool: Tool): Change {
  const error = checkGrant(draft, role, tool.binding, true)
  if (error) return { error }
  if (Object.values(tool.binding.inputs ?? {}).some(input => input.source === 'step'))
    return { error: '此工作流引用了角色的前序结果，请先修改输入映射再共享' }
  const next = { ...tool.binding, role_ids: [...tool.members, role.id] }
  if (!tool.role) return { draft: replaceTool(draft, tool, next) }
  const shared = draft.workflows?.tools ?? []
  if (shared.length >= 64) return { error: '最多可共享 64 个工作流' }
  const revoked = replaceTool(draft, tool)
  return { draft: updateBindings(revoked, undefined, 'tools', [...shared, next]) }
}

// The same card ID carries its position, pinned version and mappings
// through the move between a role's callable tool and an editable chain.
export function toolChain(tool: Tool): PendingWorkflow {
  const row = { ...tool.binding, mode: 'replace' }
  delete row.role_ids
  return { from: roleKey(tool.members[0]), trigger: 'on_demand', description: row.description, workflows: [row] }
}
