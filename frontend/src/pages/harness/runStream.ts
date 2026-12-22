import { harnessFailure, type harnessApi, type HarnessRun, type FailurePolicy, type SkillChoices, type WorkflowChoice } from '@/api/harness'
import { canonical } from '@/api/workflowValue'
import { streamEvents } from '@/api/sse'

type RunEvent =
  | { run_id: string; type: 'run.snapshot'; data: HarnessRun }
  | { run_id: string; type: 'step.delta' | 'step.thinking'; data: { position: number; text: string } }

const states = ['queued', 'running', 'paused', 'waiting_approval', 'canceled', 'succeeded', 'failed', 'needs_reconciliation']
export class InvalidRun extends Error {}

// Only compared in memory. Retrying equivalent object inputs must reuse the
// original nonce, including when JSON keys were entered in a different order.
export function submissionSignature(query: string, revision?: number, conversation?: string,
  policy?: FailurePolicy, skills?: SkillChoices, workflow?: WorkflowChoice) {
  return JSON.stringify([query, revision, conversation, policy, skills, canonical(workflow)])
}

export function checkRun(run: HarnessRun, origin: HarnessRun['origin'] | null, id?: string, conversation?: string) {
  if (!origin || typeof run?.run_id !== 'string' || !run.run_id || (id && run.run_id !== id) || run.origin !== origin ||
    (origin === 'plaza' && (typeof run.conversation_id !== 'string' || !run.conversation_id)) ||
    (conversation && run.conversation_id !== conversation) || (origin === 'debug' && run.conversation_id) ||
    typeof run.query !== 'string' || (run.answer != null && typeof run.answer !== 'string') ||
    (run.workflow_reason != null && typeof run.workflow_reason !== 'string') ||
    (run.previews_hidden != null && typeof run.previews_hidden !== 'boolean') ||
    !states.includes(run.status) || !Number.isSafeInteger(run.revision) || !Number.isSafeInteger(run.last_seq) ||
    !Array.isArray(run.steps) || run.steps.some(step => !Number.isSafeInteger(step?.position) || step.position < 0 ||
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
      [step.skill_path, step.skill_name, step.skill_scope, step.skill_version_id, step.draft_id, step.text, step.thinking, step.assignment, step.role_name, step.role_id, step.task_id, step.parent_id, step.status, step.kind,
        step.connection_name, step.auth_mode, step.tool_name, step.policy, step.effect, step.approval_id, step.approval_status, step.operation_id, step.argument_digest]
        .some(value => value != null && typeof value !== 'string'))) {
    throw new InvalidRun('运行记录与当前会话不匹配，请重新打开智能体')
  }
  if (!hidePreviews(run)) return run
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

// Each connection must start with an authoritative snapshot. No delta is
// replayed across connections or applied to a different turn.
export async function followRun(
  client: ReturnType<typeof harnessApi>, id: string, signal: AbortSignal,
  accept: (next: HarnessRun) => boolean,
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
    for await (const event of streamEvents<RunEvent>(res.body, heartbeat)) {
      if (signal.aborted || connection.signal.aborted) return
      if (event?.run_id !== id) throw new InvalidRun('运行记录与当前任务不匹配')
      if (event.type === 'run.snapshot') {
        current = event.data
      } else if ((event.type === 'step.delta' || event.type === 'step.thinking') && current) {
        const { position, text } = event.data
        const index = current.steps.findIndex(step => step.position === position)
        if (index < 0 || hidePreviews(current) || current.steps[index].kind === 'workflow' ||
          current.steps[index].status !== 'running' || typeof text !== 'string') return
        const steps = [...current.steps]
        const field = event.type === 'step.thinking' ? 'thinking' : 'text'
        steps[index] = { ...steps[index], [field]: (steps[index][field] ?? '') + text }
        current = { ...current, steps }
      } else return
      if (!accept(current) || !isActive(current) || isWaiting(current)) return
    }
  } finally {
    window.clearTimeout(idle)
    connection.abort()
  }
}
