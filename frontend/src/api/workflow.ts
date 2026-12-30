import type { AttachmentRef } from './chatAttachments'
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

export interface WorkflowAttachmentSource {
  node_id: string
  field: string
}

export interface WorkflowNode extends ApiResponseSettings {
  dataset_type?: 'document' | 'image'
  image_query_mode?: 'text' | 'image'
  image_query_source?: WorkflowAttachmentSource
  attachment_input?: boolean
  attachment_source?: WorkflowAttachmentSource
  image_source?: WorkflowAttachmentSource
  file_source?: WorkflowAttachmentSource
  receive_files?: boolean
  receive_documents?: boolean
  operation?: FileReadOperation
  text_only_output?: boolean
  include_images?: boolean
  include_files?: boolean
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

const fileOnlyOperation = { value: 'list', label: '提供文件引用', inputs: [] } as const

export const fileReadOperations = [
  { value: 'extract', label: '提取正文', inputs: [] },
  { value: 'attachments', label: '读取附件', inputs: [] },
  { value: 'images', label: '仅读取图片', inputs: ['ordinal'] },
  fileOnlyOperation,
  { value: 'read', label: '分段读取文本', inputs: ['file_id', 'filename', 'ordinal', 'all', 'offset', 'limit'] },
  { value: 'search', label: '搜索文本', inputs: ['file_id', 'filename', 'ordinal', 'all', 'query', 'offset', 'limit'] },
  { value: 'parse', label: '提取文档文字', inputs: ['file_id', 'filename', 'ordinal', 'all', 'query', 'offset', 'limit'] },
] as const

export type FileReadOperation = typeof fileReadOperations[number]['value']

export function fileReadOperation(value?: string) {
  return fileReadOperations.find(option => option.value === value) ?? fileOnlyOperation
}

export function fileReaderIncludes(node: WorkflowNode, output: 'images' | 'files'): boolean {
  const operation = node.operation || 'list'
  if (!fileReadOperations.some(item => item.value === operation)) return false
  const configured = output === 'images' ? node.include_images : node.include_files
  if (typeof configured === 'boolean') return configured
  if (operation === 'extract' || operation === 'attachments') return true
  return output === 'images' ? operation === 'images' : operation !== 'images'
}

export function fileExtractOutputs(node: WorkflowNode): WorkflowNodeOutput[] {
  if (usesReaderTextOutput(node) || isFileReaderDisabled(node)) return [{ name: 'text', type: 'array' }]
  const outputs: WorkflowNodeOutput[] = []
  if (fileReaderIncludes(node, 'files')) outputs.push({ name: 'text', type: 'array' })
  if (fileReaderIncludes(node, 'images')) outputs.push({ name: 'images', type: 'array' })
  return outputs
}

export function usesReaderTextOutput(node: WorkflowNode) {
  return node.slug === 'file_read' && node.operation === 'extract' && node.text_only_output === true
}

export function isFileReaderDisabled(node: WorkflowNode) {
  return node.slug === 'file_read' && node.include_images === false && node.include_files === false &&
    fileReadOperations.some(option => option.value === (node.operation || 'list'))
}

export function fileReaderMode(node: WorkflowNode): FileReadOperation {
  return node.operation === 'attachments' || node.operation === 'images'
    ? 'list' : fileReadOperation(node.operation).value
}

export type ReaderOutput = 'text' | 'images' | 'files'

export function promptReaderReferences(prompt: unknown) {
  return typeof prompt === 'string'
    ? Array.from(prompt.matchAll(/\{\{([^{}.\s]+)\.(text|images|files)\}\}/g),
        ([token, id, field]) => ({ token, id, field: field as ReaderOutput }))
    : []
}

function providesAttachmentOutput(node: WorkflowNode, output: ReaderOutput) {
  if (node.slug !== 'file_read' || (node.operation === 'extract' && output === 'files')) return false
  if (isFileReaderDisabled(node)) return output === 'text'
  if (usesReaderTextOutput(node)) {
    return output === 'text' && (fileReaderIncludes(node, 'files') || fileReaderIncludes(node, 'images'))
  }
  return fileReaderIncludes(node, output === 'images' ? 'images' : 'files')
}

export function fileReaderName(names: Set<string>) {
  let name = '文件读取'
  let index = 2
  while (names.has(name)) name = '文件读取 ' + index++
  return name
}

export function isFileInputType(type: string) {
  return type === 'file' || type === 'array[file]'
}

export function workflowFileInputs(graph: WorkflowGraph): WorkflowNodeInput[] {
  const start = graph.nodes.find(node => node.slug === 'start')
  return (start?.inputs?.data ?? []).filter(field => isFileInputType(field.type))
}

function fileInputNameAvailable(fields: WorkflowNodeInput[], name: string) {
  return name !== 'text' && name !== 'conversation_id' && !/[.{}\s\p{Cc}]/u.test(name) &&
    !!name && fields.filter(field => field.name === name).length === 1
}

function attachmentSourceFields(node: WorkflowNode): WorkflowNodeInput[] {
  if (!referenceableNodeID(node.id)) return []
  if (node.slug === 'start') {
    const fields = node.inputs?.data ?? []
    return fields.filter(field => isFileInputType(field.type) && fileInputNameAvailable(fields, field.name))
  }
  // Legacy readers expose a scoped file selection. An arbitrary node's
  // declared output or a lookalike value cannot grant access to attachments.
  return providesAttachmentOutput(node, 'files') ? [{ name: 'files', type: 'array[file]' }] : []
}

export function attachmentSourceOptions(graph: WorkflowGraph, readerID: string) {
  const known = new Set(graph.nodes.map(node => node.id))
  const reverse = graph.edges.filter(edge => known.has(edge.from_node_id) && known.has(edge.to_node_id))
    .map(edge => ({ from_node_id: edge.to_node_id, to_node_id: edge.from_node_id }))
  const upstream = reachable(reverse, readerID)
  return graph.nodes.filter(node => node.id !== readerID && upstream.has(node.id))
    .map(node => ({ node, fields: attachmentSourceFields(node) }))
}

function nextFileInputName(node: WorkflowNode) {
  const names = new Set((node.inputs?.data ?? []).map(field => field.name))
  let index = 2
  let name = 'attachments'
  while (names.has(name)) name = 'attachments_' + index++
  return name
}

export function updateWorkflowNode(graph: WorkflowGraph, id: string, patch: Partial<WorkflowNode>,
  previousFile?: string, nextFile?: string): WorkflowGraph {
  return { ...graph, nodes: graph.nodes.map(node => {
    if (node.id === id) return { ...node, ...patch }
    if (previousFile !== undefined && node.slug === 'knowledge_base' &&
      node.image_query_source?.node_id === id && node.image_query_source.field === previousFile) {
      return { ...node, image_query_source: nextFile === undefined ? undefined : { node_id: id, field: nextFile } }
    }
    if (previousFile !== undefined && node.slug === 'file_read' &&
      node.attachment_source?.node_id === id && node.attachment_source.field === previousFile) {
      return { ...node, attachment_source: nextFile === undefined ? undefined : { node_id: id, field: nextFile } }
    }
    return node
  }) }
}

// Attachment references inform upstream choices and cycle checks only.
// The canvas renders the explicit control edges in graph.edges.
export function workflowAttachmentDependencies(graph: WorkflowGraph): WorkflowEdge[] {
  return graph.nodes.flatMap(node => {
    const parents = new Set<string>()
    if (node.slug === 'file_read' && !isFileReaderDisabled(node) && node.attachment_source) {
      parents.add(node.attachment_source.node_id)
    }
    if (node.slug === 'knowledge_base' && node.image_query_source) {
      parents.add(node.image_query_source.node_id)
    }
    if (node.slug === 'llm') {
      for (const ref of promptReaderReferences(node.user_prompt)) {
        if (graph.nodes.some(source => source.id === ref.id && (source.slug === 'file_read' ||
          ref.field === 'images' && source.slug === 'knowledge_base' && source.dataset_type === 'image'))) {
          parents.add(ref.id)
        }
      }
    }
    return Array.from(parents, from_node_id => ({ from_node_id, to_node_id: node.id }))
  })
}

function workflowDependencyEdges(graph: WorkflowGraph) {
  const known = new Set(graph.nodes.map(node => node.id))
  const templateEdges = graph.nodes.flatMap(node => {
    if (node.slug === 'start') return []
    const refs = new Set<string>()
    for (const text of [node.system_prompt, node.user_prompt, ...(node.inputs?.data ?? []).map(input => input.value)]) {
      if (typeof text !== 'string') continue
      for (const match of text.matchAll(/\{\{([^{}.]+)\.([^{}]+)\}\}/g)) refs.add(match[1])
    }
    if (node.slug === 'output_message') {
      for (const field of node.return_fields ?? []) if (field.source === 'node' && field.node_id) refs.add(field.node_id)
    }
    return [...refs].flatMap(id => id !== node.id && known.has(id) ? [{ from_node_id: id, to_node_id: node.id }] : [])
  })
  return [...graph.edges, ...workflowAttachmentDependencies(graph), ...templateEdges]
}

function reachable(edges: WorkflowEdge[], from: string) {
  const visited = new Set<string>()
  const pending = [from]
  while (pending.length) {
    const id = pending.pop()!
    if (visited.has(id)) continue
    visited.add(id)
    for (const edge of edges) {
      if (edge.from_node_id === id && !visited.has(edge.to_node_id)) pending.push(edge.to_node_id)
    }
  }
  return visited
}

export function createsWorkflowCycle(graph: WorkflowGraph, from: string, to: string) {
  return reachable(workflowDependencyEdges(graph), to).has(from)
}

function referenceableNodeID(id: string) {
  return !!id && !/[.{}\s\p{Cc}]/u.test(id)
}

export function imageQuerySourceOptions(graph: WorkflowGraph, nodeID: string) {
  return attachmentSourceOptions(graph, nodeID)
    .filter(option => option.node.slug === 'start')
    .map(option => ({ ...option, fields: option.fields.filter(field => field.type === 'file') }))
    .filter(option => option.fields.length > 0)
}

export function hasImageQueryInput(graph: WorkflowGraph, node: WorkflowNode) {
  const source = node.image_query_source
  return node.slug === 'knowledge_base' && node.dataset_type === 'image' && node.image_query_mode === 'image' &&
    !!source && imageQuerySourceOptions(graph, node.id).some(option =>
      option.node.id === source.node_id && option.fields.some(field => field.name === source.field))
}

export function hasAttachmentInput(graph: WorkflowGraph, node: WorkflowNode) {
  const source = node.attachment_source
  return !!source && attachmentSourceOptions(graph, node.id).some(option =>
    option.node.id === source.node_id && option.fields.some(field => field.name === source.field))
}

export function attachmentReaderChoices(graph: WorkflowGraph, target: string, output: ReaderOutput) {
  const downstream = reachable(workflowDependencyEdges(graph), target)
  return graph.nodes.filter(node => node.slug === 'file_read' && referenceableNodeID(node.id) &&
    (isFileReaderDisabled(node) || hasAttachmentInput(graph, node)) &&
    providesAttachmentOutput(node, output) && !downstream.has(node.id))
}

export function workflowAttachmentCapabilities(graph: WorkflowGraph, field?: string) {
  const startID = graph.nodes.find(node => node.slug === 'start')?.id
  const searches = graph.nodes.some(node => hasImageQueryInput(graph, node) &&
    (field === undefined || node.image_query_source?.field === field))
  const readers = graph.nodes.filter(node => node.slug === 'file_read' && node.attachment_source?.node_id === startID && hasAttachmentInput(graph, node) &&
    (field === undefined || node.attachment_source?.field === field))
  return {
    images: searches || readers.some(node => fileReaderIncludes(node, 'images')),
    files: readers.some(node => fileReaderIncludes(node, 'files')),
  }
}

export function workflowAttachmentError(graph: WorkflowGraph) {
  const start = graph.nodes.find(node => node.slug === 'start')
  const fields = start?.inputs?.data ?? []
  const fileFields = fields.filter(field => isFileInputType(field.type))
  const invalid = fileFields.find(field => !fileInputNameAvailable(fields, field.name))
  if (invalid) return '文件输入参数名不能为空、重复或包含空白、点和花括号。'
  for (const node of graph.nodes) {
    if (node.slug === 'knowledge_base' && node.dataset_type === 'image' &&
      node.image_query_mode === 'image' && !hasImageQueryInput(graph, node)) {
      return '「' + node.name + '」需要连接开始节点并选择单文件参数。'
    }
    if (node.slug !== 'file_read') continue
    if (!fileReadOperations.some(option => option.value === (node.operation || 'list'))) {
      return '「' + node.name + '」的文件处理方式无效。'
    }
    if (isFileReaderDisabled(node)) continue
    const options = attachmentSourceOptions(graph, node.id)
    if (!options.length || node.attachment_source && !options.some(option => option.node.id === node.attachment_source?.node_id)) {
      return '请先通过流程连线从附件来源节点连接到「' + node.name + '」。'
    }
    if (!hasAttachmentInput(graph, node)) {
      return '「' + node.name + '」的附件来源无效，请选择上游节点的文件字段。'
    }
  }
  for (const node of graph.nodes) {
    if (node.slug !== 'llm') continue
    for (const field of fileFields) {
      const ref = '{{' + start?.id + '.' + field.name + '}}'
      if ([node.system_prompt, node.user_prompt].some(prompt => typeof prompt === 'string' && prompt.includes(ref))) {
        return '「' + node.name + '」需通过文件读取节点引用文件参数「' + field.name + '」。'
      }
    }
    const sources = { images: new Set<string>(), files: new Set<string>() }
    for (const { id, field } of promptReaderReferences(node.user_prompt)) {
      const source = graph.nodes.find(item => item.id === id)
      if (field === 'images' && source?.slug === 'knowledge_base' && source.dataset_type === 'image') {
        sources.images.add(id)
        continue
      }
      if (source && source.slug !== 'file_read') continue
      if (!attachmentReaderChoices(graph, node.id, field).some(reader => reader.id === id)) {
        return '「' + node.name + '」的用户提示词引用了无效的附件变量：' + id + '.' + field
      }
      if (field !== 'text') sources[field].add(id)
    }
    if (sources.images.size > 1 || sources.files.size > 1) {
      return '「' + node.name + '」的图片和原文件引用各只能来自一个节点。'
    }
  }
  return ''
}

const generatedReaderID = /^a77ac001-0000-4000-8000-[0-9a-f]{12}$/
const readerInputTypes = { file_id: 'string', filename: 'string', ordinal: 'int', all: 'bool', offset: 'int', limit: 'int', query: 'string' }
const readerOutputTypes = { files: 'array', images: 'array', result: 'object', results: 'array', text: 'string' }

function untouchedReaderFields(fields: WorkflowNode['inputs'] | WorkflowNode['outputs'], types: Record<string, string>) {
  if (!fields) return true
  const rows = fields.data ?? []
  if (Object.keys(fields).some(key => key !== 'data')) return false
  const names = new Set<string>()
  return rows.every(field => {
    if (!Object.prototype.hasOwnProperty.call(types, field.name) || types[field.name] !== field.type ||
      names.has(field.name) || field.required || field.value != null ||
      Object.keys(field).some(key => !['name', 'type', 'required', 'value'].includes(key))) return false
    names.add(field.name)
    return true
  })
}

function wasGeneratedReader(node: WorkflowNode | undefined, name: string, operation: 'images' | 'list'): node is WorkflowNode {
  if (!node || node.slug !== 'file_read' || node.operation !== operation || !generatedReaderID.test(node.id) ||
    node.name !== name || node.description ||
    Object.keys(node).some(key => !['id', 'name', 'slug', 'operation', 'description', 'required', 'attachment_source',
      'position', 'icon_url', 'icon_svg', 'inputs', 'outputs'].includes(key))) return false
  return untouchedReaderFields(node.inputs, { ...readerInputTypes, before: 'string' }) &&
    untouchedReaderFields(node.outputs, readerOutputTypes)
}

function referencesReader(value: unknown, readerIDs: string[]): boolean {
  if (typeof value === 'string') return readerIDs.some(id => value.includes(id))
  return !!value && typeof value === 'object' && Object.entries(value).some(([key, field]) =>
    referencesReader(key, readerIDs) || referencesReader(field, readerIDs))
}

function hasLegacyReaderOutputReference(value: unknown, readerID: string): boolean {
  if (typeof value === 'string') {
    for (const [, id, field] of value.matchAll(/\{\{([^{}.]+)\.([^{}]+)\}\}/g)) {
      if (id === readerID && field !== 'text') return true
    }
    return false
  }
  if (!value || typeof value !== 'object') return false
  if (Array.isArray(value)) return value.some(field => hasLegacyReaderOutputReference(field, readerID))
  const record = value as Record<string, unknown>
  if (record.node_id === readerID && typeof record.field === 'string' && record.field !== 'text') return true
  return Object.values(record).some(field => hasLegacyReaderOutputReference(field, readerID))
}

function hasSelectedImageOrdinal(node: WorkflowNode) {
  const ordinal = node.inputs?.data?.find(input => input.name === 'ordinal')?.value
  const value = String(ordinal ?? '').trim()
  return value !== '' && value !== '0'
}

function inGeneratedPosition(node: WorkflowNode, owner: WorkflowNode, file: boolean) {
  if (!node.position || !owner.position) return false
  const x = Math.max(40, owner.position.x - 120)
  const dy = node.position.y - owner.position.y
  return (node.position.x === x || (file && node.position.x === x + 260)) && dy >= 160 && dy % 160 === 0
}

function mergeGeneratedAttachmentReaders(graph: WorkflowGraph): WorkflowGraph {
  const byID = new Map(graph.nodes.map(node => [node.id, node]))
  if (byID.size !== graph.nodes.length) return graph
  const replacements = new Map<string, WorkflowNode>()
  const removed = new Set<string>()
  const names = new Set(graph.nodes.map(node => node.name))
  for (const model of graph.nodes) {
    if (model.slug !== 'llm' || model.image_source?.field !== 'images' || model.file_source?.field !== 'files') continue
    const image = byID.get(model.image_source.node_id)
    const file = byID.get(model.file_source.node_id)
    if (!wasGeneratedReader(image, model.name + ' · 读取图片', 'images') ||
      !wasGeneratedReader(file, model.name + ' · 列出文件', 'list') ||
      !inGeneratedPosition(image, model, false) || !inGeneratedPosition(file, model, true) ||
      image.icon_svg !== file.icon_svg || image.icon_url !== file.icon_url ||
      image.attachment_source?.field !== 'attachments' || file.attachment_source?.field !== 'attachments' ||
      image.attachment_source.node_id !== file.attachment_source.node_id ||
      byID.get(image.attachment_source.node_id)?.slug !== 'start') continue
    if (graph.edges.some(edge => [image.id, file.id].some(id => edge.from_node_id === id || edge.to_node_id === id))) continue
    const { image_source: imageSource, file_source: fileSource, ...owner } = model
    const readerIDs = [image.id, file.id]
    if (referencesReader(owner, readerIDs) || graph.nodes.some(node => {
      if (node.id === model.id) return false
      if (node.id === image.id || node.id === file.id) {
        const { id: _id, ...reader } = node
        return referencesReader(reader, readerIDs)
      }
      return referencesReader(node, readerIDs)
    })) continue
    const name = fileReaderName(names)
    names.add(name)
    replacements.set(image.id, { ...image, name, operation: 'attachments' })
    replacements.set(model.id, { ...model, image_source: imageSource, file_source: { ...fileSource, node_id: image.id } })
    removed.add(file.id)
  }
  return removed.size ? { ...graph, nodes: graph.nodes.filter(node => !removed.has(node.id))
    .map(node => replacements.get(node.id) ?? node) } : graph
}

export function migrateWorkflowAttachments(graph: WorkflowGraph, readerTemplate?: WorkflowNode): WorkflowGraph {
  const working = mergeGeneratedAttachmentReaders(graph)
  const start = working.nodes.find(node => node.slug === 'start')
  const typed = workflowFileInputs(working)
  const needsLegacy = start && (typed.length === 0 || start.attachment_input === true) &&
    working.nodes.some(node => (node.slug === 'file_read' &&
      (!node.attachment_source || node.attachment_source.node_id === start.id && node.attachment_source.field === 'attachments')) ||
      (node.slug === 'llm' && ((node.receive_files ?? node.receive_documents) === true ||
        (node.vision?.enable ?? node.vision?.Enable) === true &&
        (node.vision?.source ?? node.vision?.Source) === 'turn.attachments')))
  const source = needsLegacy && start ? { node_id: start.id, field: nextFileInputName(start) } : undefined
  const taken = new Set(graph.nodes.map(node => node.id))
  const names = new Set(working.nodes.map(node => node.name))
  const generated: WorkflowNode[] = []
  const occupied = working.nodes.flatMap(node => node.position ? [node.position] : [])
  let nextID = 1
  const readerID = () => 'a77ac001-0000-4000-8000-' + (nextID++).toString(16).padStart(12, '0')
  function addReader(target: WorkflowNode, operation: 'attachments' | 'images' | 'list') {
    let id = readerID()
    while (taken.has(id)) id = readerID()
    taken.add(id)
    const position = {
      x: Math.max(40, (target.position?.x ?? 160) - 120),
      y: (target.position?.y ?? 100) + 160,
    }
    while (occupied.some(p => Math.abs(p.x - position.x) < 240 && Math.abs(p.y - position.y) < 145)) position.y += 160
    occupied.push(position)
    const name = fileReaderName(names)
    names.add(name)
    generated.push({
      icon_url: readerTemplate?.icon_url, icon_svg: readerTemplate?.icon_svg,
      inputs: { data: Object.entries(readerInputTypes).map(([name, type]) => ({ name, type })) },
      outputs: { data: Object.entries(readerOutputTypes).map(([name, type]) => ({ name, type })) },
      id, name, description: '', slug: 'file_read', operation, attachment_source: source, position,
    })
    return id
  }
  let changed = working !== graph
  const nodes = working.nodes.map(node => {
    if (node.slug === 'start' && ('attachment_input' in node || source?.node_id === node.id)) {
      changed = true
      const next = { ...node }
      delete next.attachment_input
      if (source?.node_id === node.id) {
        next.inputs = { data: [...(node.inputs?.data ?? []), { name: source.field, type: 'array[file]' }] }
      }
      return next
    }
    const legacySource = source && (!node.attachment_source ||
      node.attachment_source.node_id === source.node_id && node.attachment_source.field === 'attachments')
    if (node.slug === 'file_read' && ('required' in node || legacySource)) {
      changed = true
      const reader: WorkflowNode = { ...node, attachment_source: legacySource ? source : node.attachment_source }
      delete reader.required
      return reader
    }
    if (node.slug !== 'llm') return node
    const { vision } = node
    const fromTurn = (vision?.source ?? vision?.Source) === 'turn.attachments'
    const oldImages = fromTurn && (vision?.enable ?? vision?.Enable) === true
    const oldFiles = (node.receive_files ?? node.receive_documents) === true
    if (!fromTurn && node.receive_files === undefined && node.receive_documents === undefined &&
      !node.image_source && !node.file_source) return node
    changed = true
    const migrated = { ...node }
    if (fromTurn) {
      const remaining = { ...vision }
      delete remaining.enable
      delete remaining.Enable
      delete remaining.source
      delete remaining.Source
      migrated.vision = Object.keys(remaining).length ? remaining : undefined
    }
    delete migrated.receive_files
    delete migrated.receive_documents
    const existing = promptReaderReferences(migrated.user_prompt).filter(ref =>
      working.nodes.some(reader => reader.id === ref.id && providesAttachmentOutput(reader, ref.field)))
    const addImages = source && oldImages && !migrated.image_source && !existing.some(ref => ref.field === 'images')
    const addFiles = source && oldFiles && !migrated.file_source && !existing.some(ref => ref.field === 'files')
    if (addImages || addFiles) {
      const node_id = addReader(node, addImages && addFiles ? 'attachments' : addImages ? 'images' : 'list')
      if (addImages) migrated.image_source = { node_id, field: 'images' }
      if (addFiles) migrated.file_source = { node_id, field: 'files' }
    }
    let prompt = typeof migrated.user_prompt === 'string' ? migrated.user_prompt : ''
    for (const [field, legacy] of [['images', migrated.image_source], ['files', migrated.file_source]] as const) {
      if (!legacy || legacy.field !== field || !referenceableNodeID(legacy.node_id)) continue
      if (existing.some(ref => ref.field === field)) continue
      const token = '{{' + legacy.node_id + '.' + field + '}}'
      prompt += (prompt ? '\n' : '') + token
    }
    if (prompt) migrated.user_prompt = prompt
    delete migrated.image_source
    delete migrated.file_source
    return migrated
  })
  const draft = changed ? { ...working, nodes: [...nodes, ...generated] } : working
  let upgraded = false
  const updated = draft.nodes.map(node => {
    const legacyAttachments = node.operation === 'attachments' && !hasSelectedImageOrdinal(node)
    const legacyExtract = node.operation === 'extract' && node.text_only_output == null
    if (node.slug !== 'file_read' || (!legacyAttachments && !legacyExtract) ||
      draft.nodes.some(other => other.id !== node.id && hasLegacyReaderOutputReference(other, node.id))) return node
    const next: WorkflowNode = { ...node, operation: 'extract', text_only_output: true, inputs: undefined }
    upgraded = true
    return { ...next, outputs: { data: fileExtractOutputs(next) } }
  })
  return upgraded ? { ...draft, nodes: updated } : draft
}

export function sameAttachmentNodes(before: WorkflowGraph, after?: WorkflowGraph) {
  const ref = (source?: WorkflowAttachmentSource) => source ? [source.node_id, source.field] : undefined
  const access = (graph: WorkflowGraph) => graph.nodes.flatMap((node): [string, unknown][] => {
    if (node.slug === 'start') return [[node.id, ['start', node.attachment_input === true, (node.inputs?.data ?? [])
      .filter(field => isFileInputType(field.type)).map(field => [field.name, field.type, field.required === true])]]]
    if (node.slug === 'file_read') return [[node.id, [fileReadOperation(node.operation).value, node.include_images,
      node.include_files, usesReaderTextOutput(node), ref(node.attachment_source)]]]
    if (node.slug === 'knowledge_base' && node.dataset_type === 'image') return [[node.id, [
      node.dataset_type, node.database_id, node.image_query_mode ?? 'text', ref(node.image_query_source),
    ]]]
    if (node.slug === 'llm') {
      const tokens = promptReaderReferences(node.user_prompt)
        .filter(ref => graph.nodes.some(source => source.id === ref.id && (source.slug === 'file_read' ||
          ref.field === 'images' && source.slug === 'knowledge_base' && source.dataset_type === 'image')))
        .map(ref => ref.token)
      if (tokens.length) return [[node.id, tokens]]
    }
    return []
  }).sort(([a], [b]) => a.localeCompare(b))
  return !!after && !after.nodes.some(node => node.slug === 'llm' &&
    ('image_source' in node || 'file_source' in node)) &&
    JSON.stringify(access(before)) === JSON.stringify(access(after))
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
          const params = upstream?.slug === 'file_read' && (upstream.operation === 'extract' || isFileReaderDisabled(upstream))
            ? fileExtractOutputs(upstream)
            : upstream?.slug === 'start' ? upstream.inputs?.data : upstream?.outputs?.data
          if (!params?.some(o => o.name === field.field && !isFileInputType(o.type) && (o.type || 'string') === type)) {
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
    if (isFileInputType(field.type) || !field.required || !field.name || field.name === 'text' || field.name === 'conversation_id') return false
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
  const fileNames = new Set(fields.filter(f => isFileInputType(f.type)).map(f => f.name))
  if (!graph.nodes.some(node => node.return_fields?.length)) {
    return fileNames.size ? Object.fromEntries(Object.entries(raw).filter(([name]) => !fileNames.has(name))) : raw
  }
  const values = new Map(Object.entries(raw))
  const data = fields.flatMap(f => {
    if (fileNames.has(f.name)) return []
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

  saveDraws: (workspaceId: string, appId: string, graph: WorkflowGraph, skipToast = false) =>
    api.post<ApiResponse<WorkflowDraws>>(
      `/v1/workspace/${workspaceId}/apps/${appId}/workflows/draws`,
      { graph },
      { skipSuccessToast: skipToast, skipErrorToast: skipToast },
    ),

  getNodeObjects: () =>
    api.get<ApiResponse<WorkflowNode[]>>(`/v1/workflows/node-objects`),

  runWorkflow: (workspaceId: string, appId: string, inputs: Record<string, unknown>, attachments?: AttachmentRef[]) =>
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
  data?: Partial<WorkflowRunNode> & { id?: string; error_code?: unknown }
}

const outputLimitCode = 'model_output_limit_reached'
const outputLimitMessage = '模型输出达到上限，请提高最大输出长度或缩小任务范围。'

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
        } else if (data?.error_code === outputLimitCode) {
          result = { status: 'failed', message: outputLimitMessage }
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
          error: !starting && status === 'failed' && data.error_code === outputLimitCode
            ? outputLimitMessage : typeof data.error === 'string' ? data.error : undefined,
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
