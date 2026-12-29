import { ChevronRight, CircleAlert, Ellipsis } from 'lucide-react'
import type { WorkflowGraph, WorkflowNode, WorkflowRunNode } from '@/api/workflow'
import { hasAttachmentInput, isFileReaderDisabled } from '@/api/workflow'
import type { CanvasMenuAnchor } from '@/components/CanvasContextMenu'
import type { NodeFailure } from '../workflowFailures'
import { NodeProgress } from '../WorkflowRunProgress'
import { NodeGlyph, workflowNodeTypeLabel } from './NodeGlyph'
import { attachmentCaption, attachmentReaderOutputs, isLegacyReaderOutput, workflowOutputType } from './display'
import { NODE_H, NODE_W } from './layout'

interface CardProps {
  graph: WorkflowGraph
  node: WorkflowNode
  selected: boolean
  event?: WorkflowRunNode
  failure?: NodeFailure
  inputFailures: Map<string, NodeFailure>
  nodeRef: (el: HTMLDivElement | null) => void
  connecting: boolean
  inspect: () => void
  locate: (id: string) => void
  onMenu: (anchor: CanvasMenuAnchor) => void
  onConnect: (out: boolean) => void
}

function subtitle(graph: WorkflowGraph, node: WorkflowNode) {
  const model = node.provider_config as { model_name?: string } | undefined
  if (node.slug === 'file_read') {
    if (isFileReaderDisabled(node)) return '未启用附件读取'
    return node.attachment_source && !hasAttachmentInput(graph, node)
      ? '附件来源不可用' : attachmentCaption(graph, node.attachment_source)
  }
  if (node.slug === 'start') return '工作流入口'
  if (model?.model_name) return model.model_name
  if (node.slug === 'code' && typeof node.language === 'string') return node.language
  const type = workflowNodeTypeLabel(node.slug)
  return (node.name !== type ? type : node.description) || type
}

export default function BoardCard({ graph, node, selected, event, failure, inputFailures,
  nodeRef, connecting, inspect, locate, onMenu, onConnect }: CardProps) {
  const { x, y } = node.position ?? { x: 0, y: 0 }
  const fields = node.slug === 'start' || node.slug === 'output_message' ? node.inputs?.data ?? []
    : attachmentReaderOutputs(node).filter(output => node.slug !== 'file_read' || !isLegacyReaderOutput(output))
  const name = node.name || '未命名节点'
  const detail = subtitle(graph, node)
  const detached = node.slug === 'intent_recognition' && node.intent_matching?.some(rule =>
    rule.node_id && !graph.edges.some(edge => edge.from_node_id === node.id && edge.to_node_id === rule.node_id))
  const invalid = node.slug === 'start' && fields.find(field => inputFailures.has(field.name))
  const compact = fields.length > 3
  const visible = compact ? fields.slice(0, 2) : fields
  if (invalid && !visible.includes(invalid)) visible[1] = invalid
  const port = (output: boolean) => (
    <button className={'wf-port ' + (output ? 'wf-port-out' : 'wf-port-in')}
      data-port-out={output ? node.id : undefined} data-port-in={output ? undefined : node.id}
      aria-label={name + (output ? '的输出端口' : '的输入端口')} title={output ? '拖动连线或点击后选择输入端口' : '输入端口'}
      aria-pressed={output ? connecting : undefined}
      onClick={e => { if (!e.detail) onConnect(output) }}>
      <span className="wf-port-circle" />
    </button>
  )
  return <div ref={nodeRef} data-node-id={node.id} data-progress={event?.incomplete ? undefined : event?.status}
    className={'wf-node' + (selected ? ' wf-node--selected' : '') + (failure ? ' wf-node--failed' : '')}
    style={{ left: x, top: y, width: NODE_W, minHeight: NODE_H }} onContextMenu={e => {
      e.preventDefault()
      e.stopPropagation()
      const origin = (e.target as Element).closest('button') ?? e.currentTarget.querySelector<HTMLButtonElement>('.wf-more')!
      onMenu({ x: e.clientX, y: e.clientY, origin })
    }}>
    {node.slug !== 'start' && port(false)}
    <div className="wf-node-header">
      <button className="wf-node-inspect" aria-pressed={selected} title={name} aria-label={'配置' + name}
        onClick={e => { if (!e.detail) inspect() }}>
        <NodeGlyph node={node} />
        <span className="wf-node-text"><strong className="wf-node-name">{name}</strong>
          {detached ? <small className="wf-missing">意图目标已断开</small> : <small title={detail}>{detail}</small>}
        </span>
      </button>
      {event && <NodeProgress event={event} />}
      <button className="wf-icon wf-more" title="节点操作" aria-haspopup="menu" aria-label={name + '的节点操作'} onClick={e => {
        const box = e.currentTarget.getBoundingClientRect()
        onMenu({ x: box.right, y: box.bottom, origin: e.currentTarget })
      }}><Ellipsis size={17} /></button>
    </div>
    {failure && <button className="wf-node-failure" title={failure.message}
      aria-label={'定位' + name + '的错误，' + failure.message} onClick={() => locate(node.id)}>
      <CircleAlert size={14} /><span>{failure.message}</span><ChevronRight size={14} />
    </button>}
    {fields.length ? <div className="wf-node-ports">
      {visible.map((field, index) => {
        const problem = node.slug === 'start' && inputFailures.get(field.name)
        const type = workflowOutputType(node, field)
        return problem ? <button key={index} className="wf-node-port wf-node-port--invalid" onClick={() => locate(problem.node.id)}>
          {field.name} 为空
        </button> : <span key={index} className="wf-node-port" title={field.name + ' · ' + type}>
          <span>{field.name || '未命名'}</span><code>{type}</code>
        </span>
      })}
      {compact && <span className="wf-node-extra" title={fields.map(f => f.name).join('、')}>共 {fields.length} 个参数</span>}
    </div> : !failure && <p className="wf-node-desc">{node.description && node.description !== detail ? node.description : '暂无参数'}</p>}
    {node.slug !== 'end' && port(true)}
  </div>
}
