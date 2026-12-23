// Public fields only. API steps have neither workspace controls nor the
// private task graph that accompanies the signed-in plaza event stream.
export interface DebugStep {
  position: number
  kind: string
  status: string
  node_id: string
  role_name: string
  is_main_role?: boolean
  is_role_result?: boolean
  text?: string
  thinking?: string
}

export interface StepView {
  steps: DebugStep[]
  previewsHidden: boolean
}

type Data = Record<string, unknown>

export const redact = (text: string, key: string) => text.split(key).join('[已隐藏 API Key]')

export function keyPrefixLength(text: string, key: string) {
  let n = Math.min(key.length - 1, text.length)
  while (n && !text.endsWith(key.slice(0, n))) n--
  return n
}

const statuses = ['queued', 'running', 'paused', 'waiting_approval', 'succeeded', 'failed', 'canceled', 'needs_reconciliation']
const modelSteps = ['agent.turn', 'model', 'llm']

export function readSteps(data: Data, key: string): StepView | undefined {
  const hidden = data.previews_hidden
  if (!Array.isArray(data.steps) || (hidden !== undefined && typeof hidden !== 'boolean') ||
    (data.include_steps !== undefined && data.include_steps !== true) ||
    (data.origin !== undefined && data.origin !== 'api') || typeof data.status !== 'string' || !statuses.includes(data.status)) return
  const steps: DebugStep[] = []
  for (const step of data.steps) {
    if (!step || step.position !== steps.length || typeof step.role_name !== 'string' ||
      typeof step.kind !== 'string' || !step.kind || typeof step.status !== 'string' || !step.status ||
      typeof step.node_id !== 'string' || !step.node_id.trim() || typeof step.is_role_result !== 'boolean' ||
      (step.is_main_role !== undefined && typeof step.is_main_role !== 'boolean')) return
    if (step.is_role_result && (hidden || step.status !== 'succeeded' || !modelSteps.includes(step.kind) || !step.text)) return
    const clean: DebugStep = {
      position: step.position, kind: redact(step.kind, key), status: redact(step.status, key),
      node_id: redact(step.node_id, key), role_name: redact(step.role_name, key), is_role_result: step.is_role_result,
    }
    if (step.is_main_role !== undefined) clean.is_main_role = step.is_main_role
    for (const field of ['text', 'thinking'] as const) {
      if (step[field] === undefined) continue
      if (typeof step[field] !== 'string') return
      if (hidden || !modelSteps.includes(step.kind)) continue
      clean[field] = redact(step[field], key)
    }
    steps.push(clean)
  }
  return { steps, previewsHidden: hidden === true }
}

// Per-connection state. Hold a possible credential suffix out of both the
// rendered step and the copyable trace, independently for each text channel.
export function stepStream(key: string) {
  const tails = new Map<string, string>()
  let revision = 0
  let status: string
  let view: StepView | undefined
  function source(step: DebugStep, data: Data) {
    const { position, kind, node_id, role_name, is_main_role } = step
    if (data.is_main_role !== is_main_role) return
    if (typeof data.node_id !== 'string' || redact(data.node_id, key) !== node_id ||
      typeof data.role_name !== 'string' || redact(data.role_name, key) !== role_name ||
      typeof data.kind !== 'string' || redact(data.kind, key) !== kind) return
    return { position, kind, node_id, role_name, is_main_role }
  }
  function visible(channel: string, text: string) {
    const safe = redact((tails.get(channel) ?? '') + text, key)
    const end = safe.length - keyPrefixLength(safe, key)
    tails.set(channel, safe.slice(end))
    return safe.slice(0, end)
  }
  return {
    get current() { return view },
    replace(data: Data) {
      if (data.origin !== 'api' || data.include_steps !== true || typeof data.status !== 'string' ||
        typeof data.revision !== 'number' || !Number.isSafeInteger(data.revision) || data.revision < Math.max(1, revision) ||
        (data.answer !== undefined && typeof data.answer !== 'string') ||
        (data.error_code !== undefined && typeof data.error_code !== 'string')) return
      const next = readSteps(data, key)
      if (!next) return
      revision = data.revision
      status = data.status
      tails.clear()
      for (const step of next.steps) {
        if (step.status !== 'running') continue
        if (step.text) step.text = visible('text' + step.position, step.text)
        if (step.thinking) step.thinking = visible('thinking' + step.position, step.thinking)
      }
      view = next
      return next.steps
    },
    append(field: 'thinking' | 'text', data: Data) {
      const { position, text } = data
      if (!view || view.previewsHidden || status !== 'running' || typeof position !== 'number' ||
        !Number.isSafeInteger(position) || typeof text !== 'string' || !text) return
      const step = view.steps[position]
      if (step?.status !== 'running' || !modelSteps.includes(step.kind)) return
      const identity = source(step, data)
      if (!identity) return
      const delta = visible(field + position, text)
      const steps = [...view.steps]
      steps[position] = { ...step, [field]: (step[field] ?? '') + delta }
      view = { ...view, steps }
      return { ...identity, text: delta }
    },
    // The preceding snapshot already contains the committed text. Keep a
    // separate, verified event in the trace without appending text again.
    completed(data: Data) {
      if (typeof data.position !== 'number' || !Number.isSafeInteger(data.position)) return
      const step = view?.steps[data.position]
      if (!step || step.status !== 'succeeded' || data.status !== step.status ||
        data.is_role_result !== step.is_role_result || data.thinking !== undefined ||
        (data.text !== undefined && typeof data.text !== 'string') ||
        (typeof data.text === 'string' ? redact(data.text, key) : undefined) !== step.text) return
      const identity = source(step, data)
      if (!identity) return
      return { ...identity, status: step.status, text: step.text, is_role_result: step.is_role_result }
    },
  }
}
