import { CircleCheck, CircleStop, LoaderCircle } from 'lucide-react'
import type { WorkflowEdge, WorkflowRunNode } from '@/api/workflow'
import './workflow-run.css'

export function workflowProgress(events: WorkflowRunNode[], edges: WorkflowEdge[]) {
  const nodes = new Map<string, WorkflowRunNode>()
  const traversed = new Map<WorkflowEdge, WorkflowRunNode['status']>()
  let current: WorkflowRunNode | undefined
  for (const event of events) {
    nodes.set(event.node_id, event)
    if (event.status === 'running') current = event
  }
  // 只标记运行时已有的连线。分支汇合后两端都可能成功，仍需核对实际命中的出口。
  for (const edge of edges) {
    const source = nodes.get(edge.from_node_id)
    const target = nodes.get(edge.to_node_id)
    if (!source || source.incomplete || source.status !== 'succeeded' || !target || target.incomplete) continue
    if (source.node_type === 'intent_recognition' && source.outputs?.matched_node_id !== target.node_id) continue
    traversed.set(edge, target.status)
  }
  return { nodes, traversed, current }
}

export function NodeProgress({ event }: { event: WorkflowRunNode }) {
  if (event.status === 'canceled' || event.incomplete) {
    return (
      <span className="wf-progress wf-progress--stopped">
        <CircleStop size={14} aria-hidden />{event.status === 'canceled' ? '已停止' : '未完成'}
      </span>
    )
  }
  if (event.status === 'running') {
    return (
      <span className="wf-progress wf-progress--running">
        <LoaderCircle className="wf-run-spin" size={14} aria-hidden />运行中
      </span>
    )
  }
  if (event.status === 'succeeded') {
    const time = event.elapsed_time
    return (
      <span className="wf-progress wf-progress--done" title={time == null ? '已完成' : `已完成，用时 ${time.toFixed(2)} 秒`}>
        <CircleCheck size={15} aria-hidden />已完成
      </span>
    )
  }
  return null
}
