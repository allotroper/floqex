import type { ImageRef } from './chatAttachments'
import { canonical, parseValue } from './workflowValue'
import { api, postStream, type ApiResponse } from './client'
import type { ApiResponseSettings } from './apiManagement'
import type { AppReleaseInfo } from './workspace'
import type { SkillBinding } from './skills'
import { streamEvents } from './sse'

export interface WorkflowNodePosition {
  x: number
  y: number
}

export interface WorkflowNodeInput {
  name: string
  type: string
  value?: unknown
  required?: boolean
}

export interface WorkflowReturnField {
  name: string
  type: string
  source: 'constant' | 'node'
  value?: unknown
  node_id?: string
  field?: string
}

export interface WorkflowNodeOutput {
  name: string
  type: string
  value?: unknown
  required?: boolean
}

/** 将节点内联 SVG 转为可供 <img src> 使用的 data URL */
export function workflowNodeIconSrc(node: Pick<WorkflowNode, 'icon_svg' | 'icon_url'>): string | undefined {
  const svg = typeof node.icon_svg === 'string' ? node.icon_svg.trim() : ''
  if (svg) {
    return `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  }
  const url = typeof node.icon_url === 'string' ? node.icon_url.trim() : ''
  return url || undefined
}

export interface WorkflowNode extends ApiResponseSettings {
  receive_documents?: boolean
  vision?: { enable?: boolean; source?: string; Enable?: boolean; Source?: string; [key: string]: unknown }
  id: string
  name: string
  description: string
  slug: string
  icon_url?: string
  icon_svg?: string
  inputs?: { data: WorkflowNodeInput[] }
  outputs?: { data: WorkflowNodeOutput[] }
  return_fields?: WorkflowReturnField[]
  intent_matching?: { intent: string; node_id: string }[]
  skill_bindings?: SkillBinding[]
  position?: WorkflowNodePosition
  [key: string]: unknown
}

export interface WorkflowEdge {
  from_node_id: string
  to_node_id: string
}

export interface WorkflowGraph {
  nodes: WorkflowNode[]
  edges: WorkflowEdge[]
}

export function receivesTurnImages(node: WorkflowNode) {
  const { vision } = node
  return node.slug === 'llm' && (vision?.enable ?? vision?.Enable) === true &&
    (vision?.source ?? vision?.Source) === 'turn.attachments'
}

export function setTurnImages(node: WorkflowNode, enable: boolean) {
  const vision = { ...node.vision, enable, source: enable ? 'turn.attachments' : undefined }
  delete vision.Enable
  delete vision.Source
  return { vision }
}

export function sameAttachmentNodes(before: WorkflowGraph, after?: WorkflowGraph) {
  const access = (graph: WorkflowGraph) => graph.nodes
    .filter(node => receivesTurnImages(node) || (node.slug === 'llm' && node.receive_documents))
    .map(node => [node.id, receivesTurnImages(node), !!node.receive_documents] as const)
    .sort(([a], [b]) => a.localeCompare(b))
  return !!after && JSON.stringify(access(before)) === JSON.stringify(access(after))
}

export function migrateLegacyStartNodeFields(graph: WorkflowGraph): WorkflowGraph {
  const legacyKnowledgeBaseInputNames = new Set(['topk', 'score_threshold'])
  return {
    ...graph,
    nodes: graph.nodes.map((n) => {
      let next: WorkflowNode = { ...n }
      if (next.slug === 'start') {
        if ((next.inputs?.data?.length ?? 0) === 0) {
          const outs = next.outputs?.data ?? []
          if (outs.length > 0) {
            next = {
              ...next,
              inputs: {
                data: outs.map((o) => ({
                  name: o.name,
                  type: o.type,
                  value: o.value,
                  required: o.required,
                })),
              },
            }
          }
        }
        return { ...next, outputs: { data: [] } }
      }

      if (next.slug === 'knowledge_base' && (next.inputs?.data?.length ?? 0) > 0) {
        const filteredInputs = next.inputs!.data.filter(
          (input) => !legacyKnowledgeBaseInputNames.has(input.name),
        )
        if (filteredInputs.length !== next.inputs!.data.length) {
          next = {
            ...next,
            inputs: {
              ...next.inputs!,
              data: filteredInputs,
            },
          }
        }
      }

      if (next.slug === 'output_message') {
        const data = (next.inputs?.data ?? []).map((input) =>
          input.name === 'answer' ? { ...input, name: 'output' } : input,
        )
        const hasOutput = data.some((i) => i.name === 'output')
        next = {
          ...next,
          inputs: {
            data: hasOutput ? data : [...data, { name: 'output', type: 'string', value: '' }],
          },
          // Keep declarations separate from historical output metadata.
          return_fields: next.return_fields ?? [],
        }
      }

      return next
    }),
  }
}

/** Preserve constants as text while editing JSON, and validate before saving. */
export function typedReturnFields(graph: WorkflowGraph): WorkflowGraph {
  const names = new Set<string>()
  return {
    ...graph,
    nodes: graph.nodes.map(node => {
      if (node.slug !== 'output_message' || !node.return_fields?.length) return node
      const return_fields = node.return_fields.map(field => {
        const { name, type } = field
        if (!name.trim() || name !== name.trim() || names.has(name)) throw new Error('返回字段名称不能为空或重复，请检查「' + name + '」')
        names.add(name)
        if (field.source === 'node') {
          const upstream = graph.nodes.find(n => n.id === field.node_id)
          const params = upstream?.slug === 'start' ? upstream.inputs?.data : upstream?.outputs?.data
          if (!params?.some(o => o.name === field.field && (o.type || 'string') === type)) {
            throw new Error('返回字段「' + name + '」的来源无效，请检查上游字段和类型')
          }
          return field
        }
        if (field.value == null) throw new Error('请为返回字段「' + name + '」设置常量')
        const text = typeof field.value === 'string' ? field.value : JSON.stringify(field.value)
        return { name, type, source: 'constant' as const, value: parseValue(field, text) }
      })
      return { ...node, return_fields }
    }),
  }
}

export function sameReturnFields(draft: WorkflowGraph, saved?: WorkflowGraph) {
  const fields = (g: WorkflowGraph) => JSON.stringify(canonical(Object.fromEntries(g.nodes
    .filter(n => n.slug === 'output_message' && n.return_fields?.length)
    .map(n => [n.id, n.return_fields]))))
  return !!saved && fields(draft) === fields(saved)
}

// Match CheckTurnInputs before uploading. Attachments can replace the chat
// text, while required business inputs still need a value.
export function missingAttachmentInput(fields: WorkflowNodeInput[], raw?: Record<string, string>) {
  return fields.find(field => {
    if (!field.required || !field.name || field.name === 'text' || field.name === 'conversation_id') return false
    const value = raw && Object.prototype.hasOwnProperty.call(raw, field.name) ? raw[field.name] : field.value
    return value == null || (typeof value === 'string' && !value.trim())
  })?.name
}

// The debug form uses text boxes. Send native types for structured outputs
// and exclude stale values left by renamed or deleted start parameters.
export function workflowDebugInputs(graph: WorkflowGraph, raw: Record<string, string>, hasAttachments = false) {
  const fields = graph.nodes.find(n => n.slug === 'start')?.inputs?.data ?? []
  const missing = hasAttachments && missingAttachmentInput(fields, raw)
  if (missing) throw new Error('请填写开始参数「' + missing + '」')
  if (!graph.nodes.some(node => node.return_fields?.length)) return raw
  const values = new Map(Object.entries(raw))
  const data = fields.flatMap(f => {
    const text = values.get(f.name) ?? ''
    const type = f.type || 'string'
    if (type !== 'string' && !text.trim()) {
      if (f.required) throw new Error('请填写开始参数「' + f.name + '」')
      return []
    }
    return [{ name: f.name, type, value: parseValue({ name: f.name, type }, text) }]
  })
  return { data }
}

export interface WorkflowDraws {
  id: string
  workspace_id: string
  app_id: string
  type: string
  graph: WorkflowGraph
  created_at?: string
  updated_at?: string
}

export const workflowApi = {
  getDraws: (workspaceId: string, appId: string) =>
    api.get<ApiResponse<WorkflowDraws>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws`,
    ),

  saveDraws: (workspaceId: string, appId: string, graph: WorkflowGraph, skipSuccessToast = false) =>
    api.post<ApiResponse<WorkflowDraws>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws`,
      { graph },
      { skipSuccessToast },
    ),

  getNodeObjects: () =>
    api.get<ApiResponse<WorkflowNode[]>>(`/v1/workflows/node-objects`),

  runWorkflow: (workspaceId: string, appId: string, inputs: Record<string, unknown>, attachments?: ImageRef[]) =>
    postStream(`/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws/run`, { inputs, attachments }),

  stopWorkflowRun: (workspaceId: string, appId: string, runId: string) =>
    api.post<ApiResponse<{ run_id: string }>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws/run/${runId}/stop`,
      {},
      { skipSuccessToast: true, skipErrorToast: true },
    ),

  releaseWorkflow: (workspaceId: string, appId: string) =>
    api.post<ApiResponse<AppReleaseInfo>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/release`,
      {},
    ),
}

export interface WorkflowRunNode {
  node_id: string
  node_type: string
  title: string
  status: 'running' | 'succeeded' | 'failed' | 'canceled'
  elapsed_time?: number
  error?: string
  error_field?: string
  /** 流结束时仍未收到该节点的 node_finished。 */
  incomplete?: boolean
  outputs?: Record<string, unknown>
}

interface StreamHandlers {
  onStart?: (id: string) => void
  onConversation: (id: string) => void
  onMessage: (chunk: string) => void
  onNodes: (nodes: WorkflowRunNode[]) => void
  onFields?: (fields: Record<string, unknown>) => void
}

type RunResult = {
  status: 'succeeded' | 'failed' | 'canceled'
  message: string
  /** 提交或执行结果未知，不可直接断言服务端未执行。 */
  interrupted?: boolean
  /** 服务端错误细节只在工作流调试日志中展示。 */
  detail?: string
}

interface WorkflowEvent {
  event?: string
  answer?: string
  output?: string
  error?: unknown
  data?: Partial<WorkflowRunNode> & { id?: string }
}

/** 调试与广场共用同一终态。message 是增量，只有 workflow_finished 能确认运行成功。 */
export async function consumeWorkflowStream(response: Response, handlers: StreamHandlers): Promise<RunResult> {
  if (!response.ok) {
    const payload = await response.json().catch(() => null)
    const detail = typeof payload?.message === 'string' ? payload.message.trim() : ''
    return { status: 'failed', message: `运行失败（HTTP ${response.status}）`, detail,
      interrupted: response.status === 408 || response.status >= 500 }
  }
  if (!response.body) return { status: 'failed', message: '无法读取响应流', interrupted: true }

  let nodes: WorkflowRunNode[] = []
  let result: RunResult = { status: 'failed', message: '响应中断，未收到完整运行结果，请重试', interrupted: true }
  try {
    for await (const { event } of streamEvents<WorkflowEvent>(response.body)) {
      const data = event.data
      if (event.event === 'workflow_finished') {
        const detail = typeof data?.error === 'string' ? data.error.trim() : ''
        if (data?.status === 'canceled') {
          result = { status: 'canceled', message: '运行已取消' }
        } else if (data?.status === 'succeeded' && !data.error && !event.error &&
          !nodes.some((n) => n.status === 'failed' || n.status === 'canceled')) {
          const fields = data.outputs?.fields
          if (fields && typeof fields === 'object' && !Array.isArray(fields)) handlers.onFields?.(fields as Record<string, unknown>)
          result = { status: 'succeeded', message: '' }
        } else {
          result = { status: 'failed', message: '运行失败，请重试', detail }
        }
        break
      }
      if (event.error || event.event === 'error') {
        result = { status: 'failed', message: '运行失败，请重试', detail: typeof event.error === 'string' ? event.error : '' }
        break
      }
      if (event.event === 'workflow_started' && typeof data?.id === 'string') {
        handlers.onStart?.(data.id)
      } else if (event.event === 'message') {
        const answer = typeof event.answer === 'string' ? event.answer : ''
        const chunk = answer || (typeof event.output === 'string' ? event.output : '')
        if (chunk) handlers.onMessage(chunk)
      } else if (event.event === 'node_started' || event.event === 'node_finished') {
        if (data?.node_id == null) break
        const nodeId = String(data.node_id)
        const previous = nodes.find((node) => node.node_id === nodeId)
        const starting = event.event === 'node_started'
        if (starting && previous) continue
        const nodeType = typeof data.node_type === 'string' ? data.node_type : previous?.node_type
        const title = typeof data.title === 'string' ? data.title : previous?.title
        const status = data.status === 'succeeded' || data.status === 'canceled' ? data.status : 'failed'
        const node: WorkflowRunNode = {
          node_id: nodeId,
          node_type: nodeType || 'unknown',
          title: title || nodeType || '未知节点',
          status: starting ? 'running' : status,
          elapsed_time: typeof data.elapsed_time === 'number' ? data.elapsed_time : undefined,
          error: typeof data.error === 'string' ? data.error : undefined,
          error_field: typeof data.error_field === 'string' ? data.error_field : undefined,
          outputs: data.outputs,
        }
        nodes = previous ? nodes.map((n) => n === previous ? node : n) : [...nodes, node]
        handlers.onNodes(nodes)
        const conversationId = node.outputs?.conversation_id
        if (node.status === 'succeeded' && node.node_type === 'start' && typeof conversationId === 'string' && conversationId) {
          handlers.onConversation(conversationId)
        }
      }
    }
  } catch {
    // 断流和损坏的事件都不能把已收到的部分回复当成成功。
  }
  if (nodes.some((n) => n.status === 'running')) {
    handlers.onNodes(nodes.map((n) => n.status === 'running' ? { ...n, status: result.status, incomplete: true } : n))
  }
  return result
}
