import type { WorkflowGraph, WorkflowNode, WorkflowRunNode } from '@/api/workflow'

export interface NodeFailure {
  node: WorkflowNode
  field?: string
  message: string
  startInput?: string
}

function inputValue(node: WorkflowNode, field: string) {
  return node.inputs?.data?.find((input) => input.name === field.slice('inputs.'.length))?.value
}

// 兼容尚未附带 error_field 的调试事件，只认节点自身明确报告的必填项。
function legacyField(node: WorkflowNode, error: string) {
  const required = /^(content|source_id|conversation_id|role) is required$/.exec(error)
  if (required && node.inputs?.data?.some((input) => input.name === required[1])) return `inputs.${required[1]}`
  if (node.slug === 'knowledge_base') {
    if (error === '知识库节点缺少 query 输入') return 'inputs.query'
    if (error === '请在知识库节点选择知识库' || error === '知识库不存在') return 'database_id'
  }
  if (node.slug === 'intent_recognition' && error === 'missing required parameter: query') return 'inputs.query'
  if (node.slug === 'llm' && error === 'missing user prompt') return 'user_prompt'
  if (error === 'workspace_id, provider_id and model_id are required for chat' ||
      error === 'chat provider or model not found or unavailable in this workspace') {
    if (node.slug === 'memory_write') return 'summary_model'
    if (node.slug === 'llm' || node.slug === 'intent_recognition') return 'provider_config'
  }
}

function failureMessage(field: string | undefined, error: string) {
  switch (field) {
    case 'inputs.rounds': return 'rounds 必须大于 0'
    case 'inputs.role': return error === 'role is required' ? '请填写 role' : 'role 仅支持 user、assistant、system、tool'
    case 'user_prompt': return '请填写用户提示词或提供输入内容'
    case 'database_id': return error === '请在知识库节点选择知识库' ? '请选择知识库' : error
    case 'provider_config': return '请选择语言模型'
    case 'summary_model': return '请选择摘要模型'
    case 'retrieval_method': return '请选择检索方式'
    case 'memory_layers': return '请至少开启一种记忆'
    case 'intent_matching': return '请添加意图和对应的目标节点'
    case 'code': return '请填写代码'
    case 'language': return '请选择支持的编程语言'
    case 'timeout_seconds': return '代码执行超时，请检查代码或调整超时时间'
  }
  if (field?.startsWith('intent_matching.')) return '请补全意图和目标节点'
  if (field?.startsWith('inputs.')) return `输入参数 ${field.slice('inputs.'.length)} 不能为空`
  if (error.startsWith('app memory embedding config ')) return '请在「记忆管理」中配置向量模型'
  if (!error) return '节点运行失败'
  return error.length > 96 ? `${error.slice(0, 96)}…` : error
}

/** 仅沿本次运行的直接变量引用定位输入，避免把组合提示词或其它上游的失败归到开始节点。 */
export function getNodeFailures(
  events: WorkflowRunNode[],
  graph: WorkflowGraph,
  inputs: Record<string, string>,
) {
  const failures = new Map<string, NodeFailure>()
  const start = graph.nodes.find((node) => node.slug === 'start')
  const outputs = events.find((event) => event.node_id === start?.id && event.status === 'succeeded')?.outputs
  for (const event of events) {
    if (event.status !== 'failed' || event.incomplete) continue
    const node = graph.nodes.find((item) => item.id === event.node_id)
    if (!node) continue
    const error = event.error?.trim() ?? ''
    const field = event.error_field || legacyField(node, error)
    const failure: NodeFailure = { node, field, message: failureMessage(field, error) }
    if (start && field && (field.startsWith('inputs.') || field === 'user_prompt')) {
      const value = field === 'user_prompt' ? node.user_prompt : inputValue(node, field)
      const source = start.inputs?.data?.find(({ name }) =>
        name !== 'conversation_id' && typeof value === 'string' && value.trim() === `{{${start.id}.${name}}}`,
      )
      if (source && !String(outputs?.[source.name] ?? inputs[source.name] ?? '').trim()) {
        const label = field === 'user_prompt' ? '用户提示词' : field.slice('inputs.'.length)
        failure.startInput = source.name
        failure.message = `${label} 为空，请填写「${start.name || '开始'}」的 ${source.name}`
      }
    }
    failures.set(node.id, failure)
  }
  return failures
}

// 日志保留运行时的诊断，画布只标注仍对应当前配置的错误。
export function isFailureCurrent(failure: NodeFailure, node: WorkflowNode, inputs: Record<string, string>) {
  const { node: original, field, startInput } = failure
  if (startInput && inputs[startInput]?.trim()) return false
  if (!field) return true
  if (field.startsWith('inputs.')) return inputValue(node, field) === inputValue(original, field)
  if (field.startsWith('intent_matching.')) return node.intent_matching === original.intent_matching
  if (field === 'memory_layers') return !node.enable_short_term && !node.enable_long_term
  return node[field] === original[field]
}
