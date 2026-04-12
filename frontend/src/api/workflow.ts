import { api, type ApiResponse } from './client'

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

  saveDraws: (workspaceId: string, appId: string, graph: WorkflowGraph) =>
    api.post<ApiResponse<WorkflowDraws>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws`,
      { graph },
    ),

  getNodeObjects: () =>
    api.get<ApiResponse<WorkflowNode[]>>(`/v1/workflows/node-objects`),

  runWorkflow: (workspaceId: string, appId: string, inputs: Record<string, unknown>) => {
    const token = localStorage.getItem('token')
    const base = import.meta.env.VITE_API_BASE ?? '/api'
    return fetch(
      `${base}/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws/run`,
      {
        method: 'POST',
        headers: {
          'Content-Type': 'application/json',
          ...(token ? { Authorization: `Bearer ${token}` } : {}),
        },
        body: JSON.stringify({ inputs }),
      },
    )
  },

  stopWorkflowRun: (workspaceId: string, appId: string, runId: string) =>
    api.post<ApiResponse<{ run_id: string }>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws/run/${runId}/stop`,
      {},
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
