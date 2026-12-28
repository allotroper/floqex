import type { ChatAttachment, AttachmentRef, FileLimits } from './chatAttachments'
import { api, postStream, type ApiResponse } from './client'
import type { ApiResponseSettings } from './apiManagement'
import type { Effect, Policy, ToolBinding } from './mcp'
import type { SkillBinding } from './skills'

export interface WorkflowField {
  name: string
  type: 'string' | 'int' | 'float' | 'bool' | 'array' | 'object'
  required?: boolean
  has_default?: boolean
}
export interface WorkflowSpec {
  accepts_files?: boolean
  accepts_documents?: boolean
  file_limits?: FileLimits
  accepts_images?: boolean
  app_id: string
  version_id: string
  name: string
  description?: string
  current: boolean
  inputs?: WorkflowField[]
  outputs?: WorkflowField[]
  writes?: boolean
}
export interface WorkflowInput {
  source: 'task' | 'current' | 'step' | 'constant' | 'argument'
  required?: boolean
  description?: string
  step_id?: string
  field?: string
  value?: unknown
}
export interface WorkflowBinding {
  forward_files?: boolean
  forward_documents?: boolean
  forward_images?: boolean
  id: string
  node_id?: string
  app_id: string
  version_id?: string
  follow_latest?: boolean
  name?: string
  description?: string
  mode?: string
  optional?: boolean
  passed_field?: string
  reason_field?: string
  allow_switch?: boolean
  reuse_from?: string
  source_binding_id?: string
  role_ids?: string[]
  inputs?: Record<string, WorkflowInput>
}
export type WorkflowStage = 'pre' | 'post' | 'tools' | 'manual'
export type NodeStage = WorkflowStage | 'handoff'
export type WorkflowSet = Partial<Record<WorkflowStage, WorkflowBinding[]>>
export function receivesFiles(role: Pick<Role, 'receive_files' | 'receive_documents'>) {
  return (role.receive_files ?? role.receive_documents) === true
}

export function forwardsFiles(binding: Pick<WorkflowBinding, 'forward_files' | 'forward_documents'>) {
  return (binding.forward_files ?? binding.forward_documents) === true
}

export function acceptsFiles(value: { accepts_files?: boolean; accepts_documents?: boolean }) {
  return (value.accepts_files ?? value.accepts_documents) === true
}

export interface WorkflowChoice {
  binding_id: string
  mode: 'agent' | 'direct'
  inputs: Record<string, unknown>
}
export interface ManualWorkflow {
  accepts_files?: boolean
  accepts_documents?: boolean
  file_limits?: FileLimits
  accepts_images?: boolean
  binding_id: string
  name: string
  description?: string
  mode: WorkflowChoice['mode']
  allow_switch?: boolean
  inputs?: WorkflowField[]
}

export interface RoleModelParams {
  temperature?: number
  top_p?: number
  max_tokens?: number
  enable_thinking?: boolean
}

export interface Role {
  receive_files?: boolean
  receive_documents?: boolean
  allow_file_history?: boolean
  receive_images?: boolean
  allow_image_history?: boolean
  id: string
  node_id?: string
  name: string
  prompt: string
  provider_id: string
  model_id: string
  model_params?: RoleModelParams
  mcp_bindings?: ToolBinding[]
  skill_bindings?: SkillBinding[]
  workflows?: WorkflowSet
  allow_skill_drafts?: boolean
  timeout_seconds?: number
  required: boolean
  allow_temporary?: boolean
  app_id?: string
  version_id?: string
  follow_latest?: boolean
}

export type LinkTrigger = 'sequence' | 'on_demand'
export interface Delegation {
  from: string
  to: string
  workflows?: WorkflowBinding[]
  trigger?: LinkTrigger
  description?: string
}
// Until both ends are connected, the draft keeps the ordered cards and
// the (optional) attached endpoint. Endpoint IDs are the canvas node keys.
export interface PendingWorkflow {
  from?: string
  to?: string
  workflows: WorkflowBinding[]
  trigger?: LinkTrigger
  description?: string
}

export interface HarnessDraft extends ApiResponseSettings {
  revision: number
  include_steps?: boolean
  workflows?: WorkflowSet
  root_role: Role
  roles: Role[]
  delegations: Delegation[]
  pending_workflows?: PendingWorkflow[]
  // Existing drafts deliver the root task by default. Only drafts can leave this open.
  end_detached?: boolean
  limits: { max_steps: number; max_depth: number; max_children: number }
  failure_policy: 'required' | 'best_effort' | 'fail_fast'
  layout: Record<string, { x: number; y: number }>
}

export type RunAction = 'pause' | 'resume' | 'cancel'
export type FailurePolicy = HarnessDraft['failure_policy']
export type PersonalScope = 'task' | 'conversation' | 'app'
export type PersonalSelection = { skill_id: string; version_id: string; scope: PersonalScope }
export type Grant = PersonalSelection & { id: string; target: string }
export type SkillChoices = { expected_skill_grants?: string[]; skip_personal_skills?: boolean; personal_skills?: PersonalSelection[]; excluded_skills?: string[] }
export interface HarnessStep {
  workflow?: {
    phase: 'harness_pre' | 'role_pre' | 'handoff' | 'manual' | 'tool' | 'role_post' | 'harness_post'
    name: string
    version_id: string
    binding_id: string
    reused?: boolean
    rejected?: boolean
    duration_ms?: number
  }
  skill_name?: string
  draft_id?: string
  loaded_skills?: string[]
  skill_path?: string
  skill_scope?: string
  skill_version_id?: string
  position: number
  kind: string
  status: string
  node_id: string
  role_name: string
  is_main_role?: boolean
  node_role_id?: string
  is_role_result?: boolean
  task_id: string
  parent_id: string
  text?: string
  thinking?: string
  assignment?: string
  connection_name?: string
  auth_mode?: 'service' | 'personal'
  tool_name?: string
  policy?: Policy
  effect?: Effect
  operation_id?: string
  duration_ms?: number
  approval_id?: string
  approval_revision?: number
  approval_status?: string
  expires_at?: number
  can_approve?: boolean
  argument_keys?: string[]
  argument_digest?: string
}

export interface HarnessRun extends ApiResponseSettings {
  attachments?: ChatAttachment[]
  // Absent on releases that predate the plaza output controls.
  include_steps?: boolean
  run_id: string
  origin: 'debug' | 'plaza'
  conversation_id: string
  version_id: string
  query: string
  status: 'queued' | 'running' | 'paused' | 'waiting_approval' | 'canceled' | 'succeeded' | 'failed' | 'needs_reconciliation'
  revision: number
  last_seq: number
  answer: string
  error_code: string
  workflow_reason?: string
  previews_hidden?: boolean
  steps: HarnessStep[]
}

// The shared Axios interceptor rejects business failures in HTTP 200 responses
// as well as HTTP errors. Its synthetic response only contains the body.
export function harnessFailure(err: unknown) {
  const response = (err as { response?: { status?: number; data?: { status?: number } } })?.response
  const status = Number(response?.data?.status)
  if (status === 998) return 403
  if (status === 999) return 401
  return response?.status ?? (status ? 422 : 0)
}

const options = { skipSuccessToast: true, skipErrorToast: true, timeout: 20000 }

// Older drafts may still include grants. Never send them back on save.
function roleForSave(role: Role & { tools?: unknown }) {
  const fields = { ...role }
  delete fields.tools
  // Older servers require an explicit opt-in to resolve the current MCP tool.
  if (role.mcp_bindings) fields.mcp_bindings = role.mcp_bindings.map(({ connection_id, tool_id }) => ({
    connection_id, tool_id, follow_latest: true, tool_version_id: '',
  }))
  return fields
}

export function harnessApi(workspace: string, app: string) {
  const path = `/workspace/${encodeURIComponent(workspace)}/apps/${encodeURIComponent(app)}`
  const base = '/v1' + path
  const draft = base + '/harness/draft'
  const url = (id: string) => base + '/runs/' + encodeURIComponent(id)

  return {
    workflows: (signal: AbortSignal) =>
      api.get<ApiResponse<{ items: WorkflowSpec[] }>>(base + '/harness/workflows', { ...options, signal }),
    manualWorkflows: (signal: AbortSignal) =>
      api.get<ApiResponse<{ items: ManualWorkflow[] }>>('/v1/plaza' + path + '/workflows', { ...options, signal }),
    draft: () => api.get<ApiResponse<HarnessDraft>>(draft, options),
    save: (body: HarnessDraft) => api.put<ApiResponse<HarnessDraft>>(draft, {
      ...body, include_steps: body.include_steps === true,
      // Linked manual entries inherit the source card's public ID on the server.
      ...(body.workflows?.manual && { workflows: { ...body.workflows, manual: body.workflows.manual.map(row =>
        row.source_binding_id ? { ...row, node_id: undefined } : row) } }),
      root_role: roleForSave(body.root_role), roles: body.roles.map(roleForSave),
    }, options),
    release: (draft_revision: number) =>
      api.post<ApiResponse<{ release_id: string; version_id: string }>>(base + '/release', { draft_revision }, options),
    debug: (query: string, request_id: string, draft_revision: number, failure_policy?: FailurePolicy, workflow?: WorkflowChoice, attachments?: AttachmentRef[]) =>
      api.post<ApiResponse<HarnessRun>>(base + '/harness/debug-runs', { query, request_id, draft_revision, failure_policy, workflow, attachments }, options),
    async grants(conversation_id: string, signal: AbortSignal) {
      const { data } = await api.get<ApiResponse<{ items: Grant[] }>>(base + '/skill-grants',
        { ...options, params: { conversation_id: conversation_id || undefined }, signal })
      const items = data.data.items
      if (!Array.isArray(items) || items.some(row => !row ||
        ![row.id, row.skill_id, row.version_id].every(id => typeof id === 'string' && id) ||
        !(row.scope === 'app' && row.target === app || row.scope === 'conversation' && conversation_id && row.target === conversation_id))) {
        throw new Error('无法核对技能授权')
      }
      return items
    },
    revokeGrant: (id: string) => api.delete(base + '/skill-grants', { ...options, params: { id } }),
    submit: (query: string, request_id: string, conversation_id?: string, failure_policy?: FailurePolicy, skills?: SkillChoices, workflow?: WorkflowChoice, attachments?: AttachmentRef[]) =>
      api.post<ApiResponse<HarnessRun>>('/v1/plaza' + path + '/runs', { query, request_id, conversation_id, failure_policy, ...skills, workflow, attachments },
        { ...options, timeout: 310_000 }),
    run: (id: string, signal: AbortSignal) => api.get<ApiResponse<HarnessRun>>(url(id), { ...options, signal }),
    events: (id: string, signal: AbortSignal) => postStream(url(id) + '/events', { stream: true }, signal),
    submission: (id: string, signal: AbortSignal) =>
      api.get<ApiResponse<HarnessRun>>(base + '/harness/submissions/' + encodeURIComponent(id), { ...options, signal }),
    command: (id: string, action: RunAction, command_id: string, expected_revision: number) =>
      api.post<ApiResponse<HarnessRun>>(url(id) + '/commands', { action, command_id, expected_revision }, options),
  }
}
