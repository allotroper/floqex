import { api, postStream, type ApiResponse } from './client'

export interface WorkflowNodePosition {
  x: number
  y: number
}

export interface WorkflowNodeInput {
  name: string
  type: string
  value?: unknown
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

export interface WorkflowNode {
  id: string
  name: string
  description: string
  slug: string
  icon_url?: string
  icon_svg?: string
  inputs?: { data: WorkflowNodeInput[] }
  outputs?: { data: WorkflowNodeOutput[] }
  intent_matching?: { intent: string; node_id: string }[]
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
          outputs: { data: [] },
        }
      }

      return next
    }),
  }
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

export interface WorkflowReleaseInfo {
  id?: string
  workspace_id?: string
  app_id?: string
  mode?: string
  last_release_at?: string
  override_configs?: unknown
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

  runWorkflow: (workspaceId: string, appId: string, inputs: Record<string, unknown>) =>
    postStream(`/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws/run`, { inputs }),

  stopWorkflowRun: (workspaceId: string, appId: string, runId: string) =>
    api.post<ApiResponse<{ run_id: string }>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws/run/${runId}/stop`,
      {},
      { skipSuccessToast: true, skipErrorToast: true },
    ),

  releaseWorkflow: (workspaceId: string, appId: string) =>
    api.post<ApiResponse<WorkflowReleaseInfo>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/release`,
      {},
    ),

  getWorkflowRelease: (workspaceId: string, appId: string) =>
    api.get<ApiResponse<WorkflowReleaseInfo>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/release`,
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
}

type RunResult = {
  status: 'succeeded' | 'failed' | 'canceled'
  message: string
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

// 服务端按 SSE 事件写入。网络分块可能切开 UTF-8 字符、换行或同一事件的多条 data 行。
async function* workflowEvents(body: ReadableStream<Uint8Array>) {
  const reader = body.getReader()
  const decoder = new TextDecoder('utf-8', { fatal: true })
  let buffer = ''
  let lines: string[] = []
  try {
    while (true) {
      const { done, value } = await reader.read()
      buffer += decoder.decode(value, { stream: !done })
      const parts = buffer.split('\n')
      buffer = done ? '' : parts.pop() ?? ''
      for (const line of parts) {
        if (line.startsWith('data:')) lines.push(line.slice(5).trimStart())
        if (!line.trim() && lines.length) {
          yield JSON.parse(lines.join('\n')) as WorkflowEvent
          lines = []
        }
      }
      if (done) return
    }
  } finally {
    void reader.cancel().catch(() => {})
    reader.releaseLock()
  }
}

/** 调试与广场共用同一终态。message 是增量，只有 workflow_finished 能确认运行成功。 */
export async function consumeWorkflowStream(response: Response, handlers: StreamHandlers): Promise<RunResult> {
  if (!response.ok) {
    const payload = await response.json().catch(() => null)
    const detail = typeof payload?.message === 'string' ? payload.message.trim() : ''
    return { status: 'failed', message: `运行失败（HTTP ${response.status}）`, detail }
  }
  if (!response.body) return { status: 'failed', message: '无法读取响应流' }

  let nodes: WorkflowRunNode[] = []
  let result: RunResult = { status: 'failed', message: '响应中断，未收到完整运行结果，请重试' }
  try {
    for await (const event of workflowEvents(response.body)) {
      const data = event.data
      if (event.event === 'workflow_finished') {
        const detail = typeof data?.error === 'string' ? data.error.trim() : ''
        if (data?.status === 'canceled') {
          result = { status: 'canceled', message: '运行已取消' }
        } else if (data?.status === 'succeeded' && !data.error && !event.error &&
          !nodes.some((n) => n.status === 'failed' || n.status === 'canceled')) {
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
