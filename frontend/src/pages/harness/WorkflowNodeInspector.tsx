import { useLayoutEffect, useRef, useState } from 'react'
import { ArrowDown, ArrowUp, Trash2, Workflow } from 'lucide-react'
import type { HarnessDraft, WorkflowBinding, NodeStage } from '@/api/harness'
import { isDeleteKey } from './BoardContextMenu'
import { bindingKey } from './graphLayout'
import { setLinkedManual, setManualOnly } from './manualAccess'
import { BindingForm, titles } from './WorkflowEditor'
import type { useWorkflows } from './WorkflowForm'
import { brokenReference, linkTrigger, updateBindings, updateHandoff } from './workflowBindings'

export type NodeEdit = {
  roleId?: string
  from?: string
  pending?: boolean
  pathLabel?: string
  stage: NodeStage
  bindingId?: string
  index?: number
}

type Props = {
  draft: HarnessDraft
  catalog: ReturnType<typeof useWorkflows<'catalog'>>
  edit: NodeEdit
  change: (draft: HarnessDraft) => void
  close: (bindingId?: string) => void
  onModify?: () => void
  onRemove: (key: string) => void
  disabled: boolean
}

// Always edit a local copy. Closing the inspector, including after moving
// the proposed insertion point, must leave the saved order and grants alone.
export function placeNode(rows: WorkflowBinding[], binding: WorkflowBinding, index: number) {
  const next = rows.filter(row => row.id !== binding.id)
  next.splice(index, 0, binding)
  return next
}

export default function WorkflowNodeInspector(props: Props) {
  const { roleId, stage, bindingId, index, pending } = props.edit
  return <NodeSettings key={[props.edit.from, roleId, stage, bindingId, index, pending].join(':')} {...props} />
}

function NodeSettings({ draft, catalog, edit, change, close, onModify, onRemove, disabled }: Props) {
  const { roleId, bindingId, index } = edit
  const pending = edit.pending && draft.pending_workflows?.find(chain => chain.workflows.some(w => w.id === bindingId))
  const mode = pending && pending.workflows.find(w => w.id === bindingId)?.mode
  const stage = mode && ['review', 'keep', 'append'].includes(mode) ? 'post' : edit.stage
  const roles = [draft.root_role, ...draft.roles]
  const role = roles.find(item => item.id === roleId)
  const upstream = roles.find(item => item.id === edit.from)
  const edge = stage === 'handoff' ? draft.delegations.find(e => e.from === edit.from && e.to === roleId) : undefined
  const rows = pending ? pending.workflows : (stage === 'handoff' ? edge?.workflows : (role ?? draft).workflows?.[stage]) ?? []
  function changed(list: WorkflowBinding[]) {
    if (pending) return { ...draft, pending_workflows: draft.pending_workflows?.map(p =>
      p === pending ? { ...p, workflows: list } : p) }
    return stage === 'handoff' ? updateHandoff(draft, edge!, list) : updateBindings(draft, role, stage, list)
  }
  const binding = rows.find(row => row.id === bindingId)
  const initial = binding ? rows.indexOf(binding) : index ?? rows.length
  const [position, setPosition] = useState(initial)
  const [modified, setModified] = useState(false)
  const [chatOnly, setChatOnly] = useState(stage === 'manual')
  const heading = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => { heading.current?.focus({ preventScroll: true }) }, [])
  const total = rows.length + (binding ? 0 : 1)
  if ((roleId != null && !role) || (role && stage === 'manual') ||
      (edit.pending ? !pending : stage === 'handoff' ? !edge || !role || !upstream || upstream.app_id : role?.app_id || edit.from != null) ||
      (bindingId != null && !binding) || !Number.isInteger(position) || position < 0 || position >= total) {
    return <div className="hw-error" role="alert">此位置已不可用，请在画布上重新选择节点。</div>
  }
  const title = stage === 'tools' ? role ? '按需调用' : '共享调用' : titles[stage]
  const headingText = chatOnly ? '工作流 · 仅手动调用'
    : pending || stage === 'manual' ? '工作流 · 待连接'
    : edge && upstream && role ? (upstream.name || upstream.id) + ' → ' + (role.name || role.id)
    : edit.pathLabel || (role?.name || 'Harness') + ' · ' + title
  const name = binding?.name || binding?.id
  const limit = role && stage === 'tools' ? 16 : 64
  const preview = binding && initial !== position
    ? brokenReference(changed(placeNode(rows, binding, position))) : ''
  function markModified() {
    setModified(true)
    onModify?.()
  }
  function move(next: number) {
    setPosition(next)
    markModified()
  }
  function save(row: WorkflowBinding, access?: WorkflowBinding) {
    if (disabled) return
    const manualOnly = row.mode === 'direct' || row.mode === 'agent'
    if (stage === 'manual' && !manualOnly || pending && manualOnly) {
      change(setManualOnly(draft, row, manualOnly))
    } else {
      const next = changed(placeNode(rows, row, position))
      change(stage === 'manual' ? next : setLinkedManual(next, row.id, access))
    }
    close(row.id)
  }
  return (
    <fieldset className="hw-node-settings" disabled={disabled} onKeyDown={event => {
      if (event.key === 'Escape' && !event.defaultPrevented && !event.nativeEvent.isComposing) {
        event.stopPropagation()
        close()
      }
    }}>
      <div className="hw-node-heading" tabIndex={-1} ref={heading}
        onKeyDown={event => {
          if (!disabled && binding && isDeleteKey(event)) {
            event.preventDefault()
            onRemove(bindingKey(binding.id))
          }
        }}>
        <Workflow size={17} aria-hidden />
        <strong>{headingText}</strong>
        {modified && <small role="status">应用后写入草稿</small>}
        {binding && <button type="button" className="he-icon he-delete" aria-label={'移除' + name}
          title="移除工作流节点" onClick={() => onRemove(bindingKey(binding.id))}><Trash2 size={16} aria-hidden /></button>}
      </div>
      {edge && <small className="hw-handoff-hint">{linkTrigger(edge) === 'on_demand'
        ? '上游角色按需调用这条分支。工作流依次执行，所有校验通过后才交给下游角色，结果返回调用者。'
        : '上游角色输出后，工作流依次执行。所有校验通过后才交给下游角色。'}</small>}
      {stage === 'tools' && <small className="hw-handoff-hint">{role
        ? '调用结果直接返回给该角色。'
        : '已连接的角色共用此节点的参数和调用说明。'}</small>}
      {pending && !chatOnly && <small className="hw-handoff-hint">{pending.trigger === 'on_demand' && pending.from
        ? '按需分支还需连接下游角色。分支启动后，这些工作流将依次执行。'
        : pending.from || pending.to || pending.workflows.length > 1 ? '请继续连接上下游节点，完成这条分支。'
        : '从角色拖线到此节点可设置执行方式。仅供用户手动调用时，请在「执行设置」中开启。'}</small>}
      {!pending && stage !== 'tools' && total > 1 && <div className="hw-node-position">
        <span aria-live="polite">{binding ? '位置' : '插入位置'} {position + 1} / {total}</span>
        <button type="button" className="he-icon" disabled={position === 0}
          onClick={() => move(position - 1)}><ArrowUp size={14} aria-hidden />上移</button>
        <button type="button" className="he-icon" disabled={position === total - 1}
          onClick={() => move(position + 1)}><ArrowDown size={14} aria-hidden />下移</button>
      </div>}
      {preview && <div role="status" className="hw-error">{preview}</div>}
      {total > limit ? <small role="alert">此处最多可添加 {limit} 个工作流节点。</small>
        : <BindingForm draft={draft} role={role} catalog={catalog} edit={{ stage, binding, edge, pending: pending || undefined }}
          position={position} onModify={markModified} onChatOnly={setChatOnly} close={() => close()} save={save} />}
    </fieldset>
  )
}
