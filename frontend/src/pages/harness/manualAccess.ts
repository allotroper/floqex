import type { HarnessDraft, PendingWorkflow, WorkflowBinding, WorkflowSpec } from '@/api/harness'
import { newBinding, updateBindings } from './workflowBindings'

// An independent chat action can occupy an otherwise empty card. Never
// turn a partially connected branch or a validation step into a shortcut.
export function canRunManuallyAlone(chain: PendingWorkflow | undefined, row: WorkflowBinding) {
  return !!chain && !chain.from && !chain.to && !chain.trigger && chain.workflows.length === 1 &&
    row.mode === 'replace' && !row.passed_field && !row.reason_field &&
    !Object.values(row.inputs ?? {}).some(input => input.source === 'step' || input.description || input.required)
}

export function linkedManual(draft: HarnessDraft, id: string) {
  return draft.workflows?.manual?.find(item => item.source_binding_id === id)
}

// Only the workflow and its version are shared. Role instructions, fixed
// arguments and private branch outputs aren't defaults for the chat form.
export function manualForNode(source: WorkflowBinding, spec: WorkflowSpec, existing?: WorkflowBinding): WorkflowBinding {
  const item = existing ?? newBinding('manual', spec)
  const sameVersion = item.version_id === source.version_id && !!item.follow_latest === !!source.follow_latest
  return {
    ...item, source_binding_id: source.id, app_id: source.app_id,
    version_id: source.version_id, follow_latest: source.follow_latest,
    reuse_from: sameVersion ? item.reuse_from : undefined,
  }
}

export function setLinkedManual(draft: HarnessDraft, sourceId: string, access?: WorkflowBinding) {
  const items = draft.workflows?.manual ?? []
  const previous = linkedManual(draft, sourceId)
  if (!previous && !access) return draft
  if (!access) return updateBindings(draft, undefined, 'manual', items.filter(row => row !== previous))
  const next = previous ? items.map(row => row === previous ? access : row) : [...items, access]
  return updateBindings(draft, undefined, 'manual', next)
}

export function setManualOnly(draft: HarnessDraft, row: WorkflowBinding, enabled: boolean) {
  // Move the card without changing its ID, so layout and selection survive.
  const items = draft.workflows?.manual ?? []
  const pending = draft.pending_workflows ?? []
  if (enabled) {
    const current = pending.find(chain => chain.workflows[0]?.id === row.id)
    if (!current || !canRunManuallyAlone(current, current.workflows[0])) return draft
    return updateBindings({ ...draft, pending_workflows: pending.filter(chain => chain !== current) },
      undefined, 'manual', [...items, row])
  }
  if (!items.some(item => item.id === row.id && !item.source_binding_id)) return draft
  const node = { ...row, mode: 'replace', reuse_from: undefined, allow_switch: undefined }
  return updateBindings({ ...draft, pending_workflows: [...pending, { workflows: [node] }] },
    undefined, 'manual', items.filter(item => item.id !== row.id))
}
