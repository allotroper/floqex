import type { HarnessRun, HarnessStep, NodeStage } from '@/api/harness'

export type RunTarget = {
  kind: 'role' | 'workflow' | 'start' | 'end'
  roleId?: string
  from?: string
  bindingId?: string
  manualBindingId?: string
  stage?: NodeStage
  roleIds?: string[]
  reference?: boolean
}

export const graphStatusLabels = {
  idle: '未执行', queued: '排队中', running: '运行中', waiting_approval: '等待审批',
  ready: '就绪', pending: '等待中', waiting: '等待中', blocked: '等待中',
  paused: '已暂停', succeeded: '已完成', failed: '失败', canceled: '已取消',
  needs_reconciliation: '等待核对', skipped: '已跳过',
}

type Status = keyof typeof graphStatusLabels

// A workflow's node_id identifies the workflow, not its owning role.
// Debug snapshots include the canvas role key whenever those IDs differ.
function nodeRoleID(step: HarnessStep) {
  return step.node_role_id ?? step.node_id
}

function matches(step: HarnessStep, target: RunTarget) {
  const { roleId, bindingId, stage } = target
  const id = nodeRoleID(step)
  if (target.kind === 'role') {
    if (!roleId) return false
    // A published team has no editable internal nodes on the caller's canvas.
    // Its children are namespaced by the complete alias and a dot.
    if (target.reference) return id === roleId && step.workflow?.phase !== 'handoff' ||
      id?.startsWith(roleId + '.')
    // Manual direct delivery may include role hooks without a single model call.
    return id === roleId && !step.workflow && step.kind !== 'workflow'
  }
  const flow = step.workflow
  if (!flow || !bindingId || flow.binding_id !== bindingId) return false
  if (roleId && roleId !== id) return false
  if (stage === 'handoff') return !!roleId && !!target.from && flow.phase === 'handoff'
  if (stage === 'tools') return flow.phase === 'tool' && (!target.roleIds || target.roleIds.includes(id))
  if (stage === 'manual') return !roleId && flow.phase === 'manual' && !step.parent_id
  if (stage !== 'pre' && stage !== 'post') return false
  return roleId ? flow.phase === 'role_' + stage : flow.phase === 'harness_' + stage && !step.parent_id
}

export function graphStepStatus(run: HarnessRun, step: HarnessStep): Status {
  if (step.workflow?.rejected) return 'failed'
  const state = step.status === 'success' ? 'succeeded' : step.status
  if (run.status === 'paused' && (state === 'queued' || state === 'running')) return 'paused'
  return Object.prototype.hasOwnProperty.call(graphStatusLabels, state) ? state as Status : 'idle'
}

// A repeated tool or parallel role may finish in reverse order. Keep every
// invocation, surface active work first and never erase a prior failure.
const priority: Status[] = [
  'needs_reconciliation', 'running', 'waiting_approval', 'paused', 'queued',
  'pending', 'waiting', 'blocked', 'ready', 'failed', 'canceled', 'succeeded', 'skipped',
]

export function graphRun(run: HarnessRun, target: RunTarget, scope: 'node' | 'connection' = 'node'): { status: Status; steps: HarnessStep[] } {
  if (target.kind === 'start') return { status: 'succeeded', steps: [] }
  if (target.kind === 'end') {
    const done = ['succeeded', 'failed', 'needs_reconciliation', 'canceled'].includes(run.status)
    return { status: done ? run.status : 'idle', steps: [] }
  }
  // Several edges may reach the same role. Only the invocation of this
  // particular parent can light the final segment into the target.
  const parents = target.from && new Set(run.steps.filter(s => nodeRoleID(s) === target.from).map(s => s.task_id))
  // A chat invocation belongs to the source card, but never traverses its
  // role or workflow connections. It runs outside the source's parent task.
  const manualId = scope === 'node' && target.kind === 'workflow' && target.manualBindingId
  const steps = run.steps.filter(step => {
    if (manualId && !step.parent_id && step.workflow?.phase === 'manual' && step.workflow.binding_id === manualId) return true
    return matches(step, target) && (!parents || parents.has(step.parent_id))
  }).sort((a, b) => a.position - b.position)
  if (steps.some(step => step.workflow?.rejected)) return { status: 'failed', steps }
  const states = new Set(steps.map(step => graphStepStatus(run, step)))
  const status = priority.find(state => states.has(state)) ?? 'idle'
  return { status, steps }
}

export function delegationRan(run: HarnessRun, from: string, to: string) {
  // parent_id is an invocation ID. A matching pair of role names, or even
  // two roles appearing in the same run, does not establish delegation.
  const parents = new Set(run.steps.filter(step => nodeRoleID(step) === from).map(step => step.task_id))
  return run.steps.some(child => nodeRoleID(child) === to && child.parent_id && parents.has(child.parent_id) &&
    child.workflow?.phase !== 'handoff')
}
