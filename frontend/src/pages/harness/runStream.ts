import { harnessFailure, type harnessApi, type HarnessRun, type HarnessStep, type FailurePolicy, type SkillChoices, type WorkflowChoice } from '@/api/harness'
import { validAttachments, type AttachmentRef } from '@/api/chatAttachments'
import { canonical } from '@/api/workflowValue'
import { streamEvents } from '@/api/sse'

const stepSource = ['node_id', 'role_name', 'kind'] as const
type StepSource = Pick<HarnessStep, typeof stepSource[number] | 'is_main_role'>
type RunEvent =
  | { run_id: string; type: 'run.started'; data: Pick<HarnessRun, 'run_id' | 'conversation_id' | 'include_steps'> }
  | { run_id: string; type: 'run.snapshot' | 'run.completed' | 'run.failed' | 'run.waiting_approval'
      | 'run.paused' | 'run.canceled' | 'run.needs_reconciliation'; data: HarnessRun }
  | { run_id: string; type: 'message.delta'; data: { text: string } }
  | { run_id: string; type: 'step.delta' | 'step.thinking'; data: Partial<StepSource> & { position: number; text: string } }
  | { run_id: string; type: 'step.completed'; data: StepSource & {
      position: number; status: 'succeeded'; is_role_result: boolean; text?: string
    } }

const states = ['queued', 'running', 'paused', 'waiting_approval', 'canceled', 'succeeded', 'failed', 'needs_reconciliation']
export class InvalidRun extends Error {}

// Only compared in memory. Retrying equivalent object inputs must reuse the
// original nonce, including when JSON keys were entered in a different order.
export function submissionSignature(query: string, revision?: number, conversation?: string,
  policy?: FailurePolicy, skills?: SkillChoices, workflow?: WorkflowChoice, attachments?: AttachmentRef[]) {
  const fields = [query, revision, conversation, policy, skills, canonical(workflow)]
  if (attachments?.length) fields.push(attachments.map(item => [item.type, item.file_id]))
  return JSON.stringify(fields)
}

// Draft debugging and releases predating include_steps keep the original transcript.
export function streamRun(run: HarnessRun) {
  return run.origin === 'debug' || run.include_steps === undefined || run.stream === true
}

export function showSteps(run: HarnessRun) {
  return run.origin === 'debug' || run.include_steps === undefined || (run.include_steps && (run.stream || !isActive(run)))
}

export function checkRun(run: HarnessRun, origin: HarnessRun['origin'] | null, id?: string, conversation?: string, preview?: string) {
  if (!origin || typeof run?.run_id !== 'string' || !run.run_id || (id && run.run_id !== id) || run.origin !== origin ||
    (origin === 'plaza' && (typeof run.conversation_id !== 'string' || !run.conversation_id)) ||
    (conversation && run.conversation_id !== conversation) || (origin === 'debug' && run.conversation_id) ||
    typeof run.query !== 'string' || !validAttachments(run.attachments, origin === 'plaza') || (!run.query.trim() && !run.attachments?.length) ||
    (run.answer != null && typeof run.answer !== 'string') ||
    (run.workflow_reason != null && typeof run.workflow_reason !== 'string') ||
    [run.include_steps, run.stream, run.async].some(flag => flag !== undefined && typeof flag !== 'boolean') ||
    (run.stream && run.async) ||
    (run.previews_hidden != null && typeof run.previews_hidden !== 'boolean') ||
    !states.includes(run.status) || !Number.isSafeInteger(run.revision) || !Number.isSafeInteger(run.last_seq) ||
    !Array.isArray(run.steps) || run.steps.some(step => !Number.isSafeInteger(step?.position) || step.position < 0 ||
      typeof step.node_id !== 'string' || !step.node_id.trim() ||
      (step.is_role_result !== undefined && typeof step.is_role_result !== 'boolean') ||
      (step.is_main_role !== undefined && typeof step.is_main_role !== 'boolean') ||
      (step.node_role_id !== undefined && (origin !== 'debug' || typeof step.node_role_id !== 'string' || !step.node_role_id)) ||
      (step.approval_revision != null && !Number.isSafeInteger(step.approval_revision)) ||
      (step.duration_ms != null && (!Number.isSafeInteger(step.duration_ms) || step.duration_ms < 0)) ||
      (step.kind === 'workflow' && !step.workflow) ||
      (step.workflow != null && (step.kind !== 'workflow' ||
        !['harness_pre', 'role_pre', 'handoff', 'manual', 'tool', 'role_post', 'harness_post'].includes(step.workflow.phase) ||
        ![step.workflow.name, step.workflow.version_id, step.workflow.binding_id].every(v => typeof v === 'string') ||
        (step.workflow.reused != null && typeof step.workflow.reused !== 'boolean') ||
        (step.workflow.rejected != null && typeof step.workflow.rejected !== 'boolean') ||
        (step.workflow.duration_ms != null && (!Number.isSafeInteger(step.workflow.duration_ms) || step.workflow.duration_ms < 0)))) ||
      (step.expires_at != null && !Number.isSafeInteger(step.expires_at)) ||
      (step.can_approve != null && typeof step.can_approve !== 'boolean') ||
      (step.loaded_skills != null && (!Array.isArray(step.loaded_skills) || step.loaded_skills.some(name => typeof name !== 'string'))) ||
      (step.argument_keys != null && (!Array.isArray(step.argument_keys) || step.argument_keys.some(key => typeof key !== 'string'))) ||
      [step.skill_path, step.skill_name, step.skill_scope, step.skill_version_id, step.draft_id, step.text, step.thinking, step.assignment, step.role_name, step.task_id, step.parent_id, step.status, step.kind,
        step.connection_name, step.auth_mode, step.tool_name, step.policy, step.effect, step.approval_id, step.approval_status, step.operation_id, step.argument_digest]
        .some(value => value != null && typeof value !== 'string'))) {
    throw new InvalidRun('运行记录与当前会话不匹配，请重新打开智能体')
  }
  const hidden = hidePreviews(run)
  if (!showSteps(run)) {
    // Waiting for a decision is actionable even when the transcript is private.
    const approvals = isWaiting(run) ? run.steps.filter(step =>
      (step.kind === 'mcp.call' || step.kind === 'run_skill_script') && step.status === 'waiting_approval' &&
      (!step.approval_status || step.approval_status === 'pending')) : []
    const live = run.stream && !hidden && (run.status === 'queued' || run.status === 'running')
    return { ...run, answer: run.status === 'succeeded' ? run.answer : live ? preview ?? '' : '',
      steps: approvals.map(step => ({ ...step, assignment: undefined, text: undefined, thinking: undefined })) }
  }
  if (!hidden) return run
  // A postprocessor owns delivery for the whole team. Never render a stale
  // assignment or draft answer from a restored or historical snapshot.
  return { ...run, previews_hidden: true, answer: run.status === 'succeeded' ? run.answer : '',
    steps: run.steps.map(step => ({ ...step, assignment: undefined, text: undefined, thinking: undefined })) }
}

function hidePreviews(run: HarnessRun) {
  return run.previews_hidden || run.steps.some(step => step.workflow?.phase === 'handoff' ||
    step.workflow?.phase === 'harness_post' || step.workflow?.phase === 'role_post')
}

export function isActive(run: HarnessRun) {
  return ['queued', 'running', 'paused', 'waiting_approval'].includes(run.status)
}

export function isWaiting(run?: HarnessRun | null) {
  return run?.status === 'paused' || run?.status === 'waiting_approval'
}

// Only text from an authorized public field reaches the UI. Older models may
// also emit reasoning tags inline, including an unfinished block while streaming.
export function publicText(text?: string) {
  if (!text || typeof text !== 'string') return ''
  if (!text.includes('<')) return text
  return text.replace(/<(think|thinking|reasoning|analysis)\b[^>]*>[\s\S]*?(?:<\/\1\s*>|$)/gi, '')
}

// 开启协作记录时，主角色的公开正文随步骤快照和 step.delta 到达。
// 这一轮仍可能转为调用工具或委派，只从当前快照派生预览，不修改 run.answer。
export function plazaReplyPreview(run: HarnessRun | null): { text: string; position?: number } | undefined {
  if (!run || run.origin !== 'plaza' || !run.stream || hidePreviews(run)) return
  if (run.include_steps === false && (run.status === 'queued' || run.status === 'running')) {
    const text = publicText(run.answer)
    if (text) return { text }
  }
  if (run.include_steps !== true || run.status !== 'running') return
  const step = run.steps.find(row => row.kind === 'agent.turn' && row.status === 'running' &&
    row.is_main_role === true && row.parent_id === '')
  if (!step) return
  const text = publicText(step.text)
  if (text) return { text, position: step.position }
}

// A new connection resets previews. Answer-only streams have no step
// snapshot, so bind their metadata to the authenticated submission or GET.
export async function followRun(
  client: ReturnType<typeof harnessApi>, id: string, signal: AbortSignal,
  accept: (next: HarnessRun, preview?: string) => boolean, initial?: HarnessRun | null,
) {
  const connection = new AbortController()
  let idle: number | undefined
  const heartbeat = () => {
    window.clearTimeout(idle)
    idle = window.setTimeout(() => connection.abort(), 45000)
  }
  heartbeat()
  try {
    const res = await client.events(id, AbortSignal.any([signal, connection.signal]))
    if (!res.ok || !res.body || !res.headers.get('content-type')?.includes('text/event-stream')) {
      const data = await res.json().catch(() => null)
      const status = harnessFailure({ response: { status: res.status, data } })
      if (status === 401 || status === 403) throw new InvalidRun('此运行已不可访问')
      return
    }
    let current: HarnessRun | undefined
    let preview = ''
    for await (const { name, event } of streamEvents<RunEvent>(res.body, heartbeat)) {
      if (signal.aborted || connection.signal.aborted) return
      if (event?.run_id !== id) throw new InvalidRun('运行记录与当前任务不匹配')
      if (name && name !== event.type) return
      if (event.type === 'run.started') {
        if (event.data?.run_id !== id || initial?.run_id !== id || initial.origin !== 'plaza' ||
          !initial.stream || event.data.conversation_id !== initial.conversation_id ||
          typeof event.data.include_steps !== 'boolean' || event.data.include_steps !== initial.include_steps) {
          throw new InvalidRun('运行记录与当前任务不匹配')
        }
        preview = ''
        current = event.data.include_steps ? undefined : initial
        if (!current) continue
      } else if (event.type === 'message.delta') {
        if (!current || current.origin !== 'plaza' || current.include_steps !== false || !current.stream ||
          typeof event.data?.text !== 'string') return
        // A postprocessor may deliver a final delta just before run.completed.
        // Skip the preview but keep listening for the confirmed answer.
        if (hidePreviews(current)) continue
        preview += event.data.text
      } else if (event.type === 'step.delta' || event.type === 'step.thinking' || event.type === 'step.completed') {
        if (!current || !showSteps(current) || !event.data) return
        const data = event.data
        const { position, text } = data
        const index = current.steps.findIndex(step => step.position === position)
        const step = current.steps[index]
        if (!step || data.is_main_role !== step.is_main_role) return
        // A position-only delta can arrive during a rolling server update.
        if ((event.type === 'step.completed' || stepSource.some(key => data[key] !== undefined)) &&
          !stepSource.every(key => typeof data[key] === 'string' && data[key] === step[key])) return
        if (event.type === 'step.completed') {
          // The preceding snapshot already contains the committed step.
          if (!current.include_steps || step.status !== 'succeeded' || event.data.status !== step.status ||
            typeof event.data.is_role_result !== 'boolean' || event.data.is_role_result !== step.is_role_result ||
            text !== step.text) return
          continue
        }
        if (hidePreviews(current) || step.kind !== 'agent.turn' || step.status !== 'running' || typeof text !== 'string') return
        const steps = [...current.steps]
        const field = event.type === 'step.thinking' ? 'thinking' : 'text'
        steps[index] = { ...steps[index], [field]: (steps[index][field] ?? '') + text }
        current = { ...current, steps }
      } else if (event.type === 'run.snapshot' || event.type === 'run.completed' ||
        event.type === 'run.failed' || event.type === 'run.waiting_approval' || event.type === 'run.paused' ||
        event.type === 'run.canceled' || event.type === 'run.needs_reconciliation') {
        if (event.data?.run_id !== id) throw new InvalidRun('运行记录与当前任务不匹配')
        current = event.data
        preview = ''
      } else return
      if (!accept(current, preview) || !isActive(current) || isWaiting(current)) return
    }
  } finally {
    window.clearTimeout(idle)
    connection.abort()
  }
}
