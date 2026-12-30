import {
  attachmentReaderChoices, fileExtractOutputs, fileReadOperation, fileReaderIncludes, fileReaderMode, isFileReaderDisabled,
  type WorkflowAttachmentSource, type WorkflowGraph, type WorkflowNode, type WorkflowNodeInput, type WorkflowNodeOutput,
} from '@/api/workflow'

export function addableTemplates(templates: WorkflowNode[]) {
  return templates.filter(node => node.slug !== 'start')
}

export function attachmentCaption(graph: WorkflowGraph | null, source?: WorkflowAttachmentSource) {
  const node = graph?.nodes.find(item => item.id === source?.node_id)
  return source && node ? node.name + ' · ' + source.field : '未选择文件参数'
}

export function legacyReaderInputs(node: WorkflowNode): WorkflowNodeInput[] {
  if (node.slug !== 'file_read' || node.operation === 'extract') return []
  const selectorFields: readonly string[] = fileReadOperation(fileReaderMode(node)).inputs
  const files = fileReaderIncludes(node, 'files')
  const images = fileReaderIncludes(node, 'images')
  return (node.inputs?.data ?? []).filter(input => {
    if (files && selectorFields.includes(input.name)) return true
    if (!images || input.name !== 'ordinal' || input.value == null) return false
    return typeof input.value !== 'string' || input.value.trim() !== ''
  })
}

export function isLegacyReaderOutput(output: WorkflowNodeOutput) {
  return output.name !== 'text'
}

export function fileReaderPromptNodes(graph: WorkflowGraph, consumerID: string): WorkflowNode[] {
  return attachmentReaderChoices(graph, consumerID, 'text').map(reader => ({
    ...reader,
    inputs: undefined,
    outputs: { data: attachmentReaderOutputs(reader).filter(output => !isLegacyReaderOutput(output)) },
  }))
}

export function attachmentReaderOutputs(node: WorkflowNode, consumer?: WorkflowNode): WorkflowNodeOutput[] {
  if (node.slug !== 'file_read') return node.outputs?.data ?? []
  if (node.operation === 'extract' || isFileReaderDisabled(node)) return fileExtractOutputs(node)
  const files = fileReaderIncludes(node, 'files')
  const images = fileReaderIncludes(node, 'images')
  if (!files) return images ? [{ name: 'images', type: 'array' }] : []
  const mode = fileReadOperation(fileReaderMode(node))
  if (mode.value === 'list') {
    const referenced = new Set((consumer?.return_fields ?? [])
      .filter(field => field.source === 'node' && field.node_id === node.id).map(field => field.field))
    for (const value of [consumer?.system_prompt, consumer?.user_prompt, ...(consumer?.inputs?.data ?? []).map(input => input.value)]) {
      if (typeof value !== 'string') continue
      for (const match of value.matchAll(/\{\{([^{}.]+)\.([^{}]+)\}\}/g)) {
        if (match[1] === node.id) referenced.add(match[2])
      }
    }
    const legacy = (node.outputs?.data ?? []).filter(output => output.name !== 'files' &&
      output.name !== 'images' && output.name !== 'text' && referenced.has(output.name))
    return [{ name: 'text', type: 'array' }, ...(images ? [{ name: 'images', type: 'array' }] : []),
      { name: 'files', type: 'array' }, ...legacy]
  }
  return [{ name: 'text', type: 'string' }, ...(images ? [{ name: 'images', type: 'array' }] : []),
    { name: 'files', type: 'array' }, { name: 'result', type: 'object' }, { name: 'results', type: 'array' }]
}

export function workflowOutputType(node: WorkflowNode, output: WorkflowNodeOutput) {
  if (node.slug === 'file_read' && output.name === 'files') return 'Array[File]'
  if (output.name === 'images' && (node.slug === 'file_read' || node.dataset_type === 'image')) return 'Array[Image]'
  if (node.slug === 'file_read' && output.name === 'text' && output.type === 'array') return 'Array[String]'
  return output.type
}
