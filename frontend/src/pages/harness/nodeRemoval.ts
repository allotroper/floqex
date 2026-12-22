import type { HarnessDraft, WorkflowBinding } from '@/api/harness'
import { cleanLayout, detachRole, removePending } from './boardActions'
import { bindingKey, roleKey } from './graphLayout'
import { updateBindings, updateHandoff, withoutShared } from './workflowBindings'

type Removal = {
  title: string
  description: string
  confirmText: string
  draft: HarnessDraft
  roleId?: string
}

// Preview one immutable edit. The canvas and the inspector commit it only
// after confirmation. Leave references intact for the usual save validation.
export function nodeRemoval(draft: HarnessDraft, key: string): Removal | undefined {
  function manualWarning(next: HarnessDraft) {
    const closed = draft.workflows?.manual?.some(row =>
      row.source_binding_id && !next.workflows?.manual?.some(item => item.id === row.id))
    return closed ? '同时关闭相关节点的对话手动调用。' : ''
  }
  const role = draft.roles.find(r => roleKey(r.id) === key)
  if (role) {
    const id = role.id
    const next = cleanLayout({
      ...detachRole(draft, id),
      workflows: withoutShared(draft.workflows, id),
      roles: draft.roles.filter(r => r.id !== id),
      delegations: draft.delegations.filter(edge => edge.from !== id && edge.to !== id),
    })
    return {
      title: '确认删除子智能体？',
      description: '将从当前草稿中移除「' + (role.name.trim() || '未命名子智能体') + '」及其委派连线、线上的工作流节点和工作流授权。' +
        manualWarning(next) + (role.app_id ? '不会删除被引用的智能体。' : ''),
      confirmText: '删除',
      roleId: id,
      draft: next,
    }
  }
  if (!key.startsWith('binding:')) return
  const matches = (row: WorkflowBinding) => bindingKey(row.id) === key
  function remove(row: WorkflowBinding, next: HarnessDraft, description: string): Removal {
    const cleaned = cleanLayout(next)
    return {
      title: '移除「' + (row.name || row.id) + '」？',
      description: description + manualWarning(cleaned) + '原工作流不受影响。',
      confirmText: '移除节点',
      draft: cleaned,
    }
  }
  for (const chain of draft.pending_workflows ?? []) {
    const row = chain.workflows.find(matches)
    if (row) return remove(row, removePending(draft, row.id), '移除该节点及其连线，保留其他节点。')
  }
  for (const edge of draft.delegations) {
    const row = edge.workflows?.find(matches)
    if (!row || !edge.workflows) continue
    const list = edge.workflows.filter(item => item !== row)
    const next = updateHandoff(draft, edge, list)
    if (list.length) return remove(row, next, '其余工作流将按原顺序执行。引用此节点的步骤需重新配置。')
    return remove(row, next, edge.trigger === 'sequence'
      ? '移除后，上游角色完成输出时将直接启动下游角色。'
      : '移除后，上游角色可按需直接委派给下游角色。')
  }
  for (const owner of [undefined, draft.root_role, ...draft.roles]) {
    for (const stage of ['pre', 'post', 'tools', 'manual'] as const) {
      const rows = (owner ?? draft).workflows?.[stage]
      const row = rows?.find(matches)
      if (!row || !rows || row.source_binding_id) continue
      const next = updateBindings(draft, owner, stage, rows.filter(item => item !== row))
      if (stage === 'tools') return remove(row, next, owner
        ? '将撤销「' + (owner.name || owner.id) + '」对该节点的调用权限。'
        : '将撤销所有已连接角色对该节点的调用权限。')
      if (stage === 'manual') return remove(row, next, '将从当前草稿的手动调用菜单中移除该工作流。')
      return remove(row, next, '将从当前草稿移除此工作流节点。引用它的步骤需重新配置。')
    }
  }
}
