import { useEffect, useLayoutEffect, useState, useRef, useCallback, useMemo, type ReactNode } from 'react'
import { Braces, Brackets, ChevronRight, CircleAlert, FileText, Files, Hash, LocateFixed, Radical, SquareCheck, Type } from 'lucide-react'
import { getNodeFailures, isFailureCurrent, type NodeFailure } from './workflowFailures'
import WorkflowReturnFields from './WorkflowReturnFields'
import { showToast } from '@/utils/toast'
import { NodeProgress, workflowProgress } from './WorkflowRunProgress'
import SkillBindings from './skills/SkillBindings'
import { useParams, Link, useNavigate } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import {
  workflowApi,
  typedReturnFields,
  sameReturnFields,
  attachmentReaderChoices,
  promptReaderReferences,
  addAttachmentInput,
  attachmentStartSource,
  attachmentStartSources,
  isFileInputType,
  updateWorkflowNode,
  createsWorkflowCycle,
  hasAttachmentInput,
  migrateWorkflowAttachments,
  workflowAttachmentCapabilities,
  workflowAttachmentDependencies,
  workflowAttachmentError,
  fileReadOperation,
  fileReaderIncludes,
  fileReaderMode,
  fileReaderName,
  fileExtractOutputs,
  sameAttachmentNodes,
  workflowDebugInputs,
  workflowFileInputs,
  consumeWorkflowStream,
  type WorkflowRunNode,
  migrateLegacyStartNodeFields,
  workflowNodeIconSrc,
  type WorkflowNode,
  type WorkflowNodeInput,
  type WorkflowNodeOutput,
  type WorkflowAttachmentSource,
  type WorkflowGraph,
  type WorkflowEdge,
} from '@/api/workflow'
import { providerLabel } from '@/api/provider'
import { workspaceApi, type App, type Provider, type Dataset, type Pager } from '@/api/workspace'
import {
  datasetApi,
  DEFAULT_RETRIEVAL_METHOD,
  parseRetrievalMethodFromApi,
  retrievalMethodPayloadToGoShape,
} from '@/api/dataset'
import { sameResponseMode } from '@/api/apiManagement'
import PublishMenu from '@/components/PublishMenu'
import ApiResponseMode from '@/components/ApiResponseMode'
import Checkbox from '@/components/Checkbox'
import { isImageFile } from '@/api/chatAttachments'
import ChatAttachments, { useDebugAttachmentAccess, useAttachmentDraft } from '@/components/ChatAttachments'
import Select from '@/components/Select'
import type { GroupedSelectGroup } from '@/components/GroupedSelect'
import KnowledgeBaseRetrievalSettings from '@/components/KnowledgeBaseRetrievalSettings'
import WorkspaceGroupedModelSelect from '@/components/WorkspaceGroupedModelSelect'
import MemoryManagement from '@/components/MemoryManagement'
import CodeEditor from '@/components/CodeEditor'
import ConfirmDialog from '@/components/ConfirmDialog'
import { getApiErrorMessage } from '@/api/client'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

const NODE_W = 220
const NODE_H = 80
const GRID_SIZE = 20
const PORT_R = 6
const NODE_BORDER_W = 1

function portOutCenterX(nodeX: number): number {
  return nodeX + NODE_W - NODE_BORDER_W + 2
}
function portInCenterX(nodeX: number): number {
  return nodeX + NODE_BORDER_W - 2
}
function portCenterY(nodeY: number, nodeHeight: number): number {
  return nodeY + nodeHeight / 2
}

const PARAM_TYPES = ['string', 'int', 'float', 'bool', 'array', 'object'].map((value) => ({ value, label: value }))
const START_PARAM_TYPES = [
  { value: 'string', label: '文本', icon: Type },
  { value: 'int', label: '整数', icon: Hash },
  { value: 'float', label: '浮点数', icon: Radical },
  { value: 'bool', label: '布尔值', icon: SquareCheck },
  { value: 'array', label: '数组', icon: Brackets },
  { value: 'object', label: '对象', icon: Braces },
  { value: 'file', label: '单文件', icon: FileText },
  { value: 'array[file]', label: '文件列表', icon: Files },
].map(option => ({ ...option, hint: option.value }))
const CODE_LANGUAGES = ['python', 'javascript'].map((value) => ({ value, label: value }))
const BOOLEAN_OPTIONS = [
  { value: '', label: '未设置' },
  { value: 'true', label: 'true' },
  { value: 'false', label: 'false' },
]

const WORKFLOW_NODE_TYPE_LABELS: Record<string, string> = {
  start: '开始',
  llm: 'LLM',
  code: '代码',
  conversation: '会话',
  message: '消息',
  knowledge_base: '知识库',
  intent_recognition: '意图识别',
  memory_write: '记忆添加',
  memory_read: '记忆读取',
  file_read: '文件读取',
  output_message: '输出消息',
  end: '结束',
}

function workflowNodeTypeLabel(slug: string, templateName?: string): string {
  const t = templateName?.trim()
  if (t) return t
  return WORKFLOW_NODE_TYPE_LABELS[slug] ?? slug
}

const CODE_TEMPLATES: Record<string, string> = {
  python: `def main(args: Args) -> Output:
    params = args.get("params", {})
    # 在此编写你的代码逻辑
    result = {
        "output": params,
    }
    return result
`,
  javascript: `function main(args) {
    const params = args.params || {};
    // 在此编写你的代码逻辑
    const result = {
        output: params,
    };
    return result;
}
`,
}

/** 与智能体列表中「工作流」类型一致的画布标识图标 */
function WorkflowAppToolbarIcon() {
  return (
    <svg
      width="32"
      height="32"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden
    >
      <rect x="2" y="4" width="6" height="6" rx="1" />
      <path d="M8 7h4" />
      <rect x="14" y="4" width="6" height="6" rx="1" />
      <path d="M8 17h4" />
      <rect x="2" y="14" width="6" height="6" rx="1" />
      <rect x="14" y="14" width="6" height="6" rx="1" />
    </svg>
  )
}

/** 与智能体列表中「常规」类型一致 */
function NormalAppNavIcon() {
  return (
    <svg
      width="32"
      height="32"
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="2"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden
    >
      <path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z" />
    </svg>
  )
}

function appModeTypeLabel(mode?: string): string {
  if (mode === 'normal') return '常规'
  if (mode === 'workflow') return '工作流'
  return '智能体'
}

type InteractionMode = 'idle' | 'pan' | 'drag-node' | 'connect'

interface ConnectingState {
  fromNodeId: string
  startX: number
  startY: number
  mouseX: number
  mouseY: number
}

function edgePath(
  from: { x: number; y: number },
  to: { x: number; y: number },
  fromHeight: number,
  toHeight: number,
) {
  const startX = portOutCenterX(from.x)
  const startY = portCenterY(from.y, fromHeight)
  const endX = portInCenterX(to.x)
  const endY = portCenterY(to.y, toHeight)
  const cx = (startX + endX) / 2
  // 向左换行时从两排节点之间绕行，避免连线穿过卡片。
  const gap = to.y - (from.y + fromHeight)
  if (to.x < from.x && gap >= 80) {
    const y = to.y - gap * Math.min(0.7, (startX - endX) / 1100)
    const right = startX + 16
    const left = endX - 14
    return {
      d: `M${startX},${startY} Q${right},${startY} ${right},${startY + 16}
          V${y - 12} Q${right},${y} ${right - 12},${y}
          H${left + 12} Q${left},${y} ${left},${y + 12}
          V${endY - 14} Q${left},${endY} ${endX},${endY}`,
      label: { x: cx, y: y - 7 },
    }
  }
  return { d: `M${startX},${startY} C${cx},${startY} ${cx},${endY} ${endX},${endY}` }
}

function connectPreviewPath(from: { x: number; y: number }, to: { x: number; y: number }) {
  const cx = (from.x + to.x) / 2
  return `M${from.x},${from.y} C${cx},${from.y} ${cx},${to.y} ${to.x},${to.y}`
}

function getDirectDownstreamNodes(graph: WorkflowGraph, nodeId: string): WorkflowNode[] {
  const downstreamIds = new Set<string>()
  for (const e of graph.edges) {
    if (e.from_node_id === nodeId) {
      downstreamIds.add(e.to_node_id)
    }
  }
  return graph.nodes.filter((n) => downstreamIds.has(n.id))
}

function getUpstreamNodes(graph: WorkflowGraph, nodeId: string): WorkflowNode[] {
  const edges = [...graph.edges, ...workflowAttachmentDependencies(graph)]
  const visited = new Set<string>()
  const queue: string[] = []
  for (const e of edges) {
    if (e.to_node_id === nodeId) {
      visited.add(e.from_node_id)
      queue.push(e.from_node_id)
    }
  }
  while (queue.length > 0) {
    const cur = queue.shift()!
    for (const e of edges) {
      if (e.to_node_id === cur && !visited.has(e.from_node_id)) {
        visited.add(e.from_node_id)
        queue.push(e.from_node_id)
      }
    }
  }
  const consumer = graph.nodes.find(node => node.id === nodeId)
  return graph.nodes.filter((n) => n.id !== nodeId && visited.has(n.id)).map(node =>
    node.slug === 'file_read' ? { ...node, outputs: { data: attachmentReaderOutputs(node, consumer).filter(output =>
      node.operation === 'extract' || output.name !== 'text' || output.type !== 'array') } }
      : node.slug === 'start' ? { ...node, inputs: { data: (node.inputs?.data ?? []).filter(input => !isFileInputType(input.type)) } }
      : node)
}

function attachmentCaption(graph: WorkflowGraph | null, source?: WorkflowAttachmentSource) {
  const node = graph?.nodes.find(item => item.id === source?.node_id)
  return source && node && graph && attachmentStartSources(graph).some(option =>
    option.node_id === source.node_id && option.field === source.field) ? node.name + ' · ' + source.field : '未选择文件参数'
}

function attachmentReaderOutputs(node: WorkflowNode, consumer?: WorkflowNode): WorkflowNodeOutput[] {
  if (node.slug !== 'file_read') return node.outputs?.data ?? []
  if (node.operation === 'extract') return fileExtractOutputs(node)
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

function workflowOutputType(node: WorkflowNode, output: WorkflowNodeOutput) {
  if (node.slug === 'file_read' && output.name === 'files') return 'Array[File]'
  if (node.slug === 'file_read' && output.name === 'images') return 'Array[Image]'
  if (node.slug === 'file_read' && output.name === 'text' && output.type === 'array') return 'Array[String]'
  return output.type
}

function parseCodeOutputKeys(language: string, code: string): string[] {
  if (!code.trim()) return []
  const isPython = language === 'python' || language === 'py'

  const returnMatches = [...code.matchAll(/\breturn\b/g)]
  if (returnMatches.length === 0) return []
  const returnIdx = returnMatches[returnMatches.length - 1].index!
  const afterReturn = code.slice(returnIdx).replace(/^return\s+/, '')

  let objectStart = -1
  if (afterReturn.trimStart().startsWith('{')) {
    objectStart = code.indexOf('{', returnIdx)
  } else {
    const varMatch = afterReturn.match(/^([a-zA-Z_]\w*)/)
    if (varMatch) {
      const varName = varMatch[1]
      const patterns = [
        new RegExp(`(?:const|let|var)\\s+${varName}\\s*=\\s*\\{`, 'g'),
        new RegExp(`\\b${varName}\\s*=\\s*\\{`, 'g'),
      ]
      let lastBrace = -1
      for (const pat of patterns) {
        let m
        while ((m = pat.exec(code)) !== null) {
          if (m.index < returnIdx) {
            const bp = code.indexOf('{', m.index)
            if (bp > lastBrace) lastBrace = bp
          }
        }
      }
      if (lastBrace >= 0) objectStart = lastBrace
    }
  }
  if (objectStart < 0) return []

  let depth = 0
  let closeIdx = -1
  for (let ci = objectStart; ci < code.length; ci++) {
    if (code[ci] === '{') depth++
    else if (code[ci] === '}') {
      depth--
      if (depth === 0) { closeIdx = ci; break }
    }
  }
  if (closeIdx < 0) return []
  const inner = code.slice(objectStart + 1, closeIdx)

  const keys: string[] = []
  depth = 0
  let i = 0
  while (i < inner.length) {
    const ch = inner[i]
    if (ch === '{' || ch === '[' || ch === '(') { depth++; i++; continue }
    if (ch === '}' || ch === ']' || ch === ')') { depth--; i++; continue }
    if (depth === 0) {
      if (isPython) {
        const m = inner.slice(i).match(/^(["'])([a-zA-Z_]\w*)\1\s*:/)
        if (m) { keys.push(m[2]); i += m[0].length; continue }
      } else {
        const m = inner.slice(i).match(/^([a-zA-Z_]\w*)\s*:/)
        if (m) { keys.push(m[1]); i += m[0].length; continue }
      }
    }
    i++
  }
  return [...new Set(keys)]
}

interface VarRefInputProps {
  value: string
  onChange: (val: string) => void
  placeholder?: string
  multiline?: boolean
  rows?: number
  upstreamNodes: WorkflowNode[]
}

const VAR_REF_RE = /\{\{([^}.]+)\.([^}]+)\}\}/g

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}

function VarRefInput({ value, onChange, placeholder, multiline, upstreamNodes }: VarRefInputProps) {
  const [showPopup, setShowPopup] = useState(false)
  const [pickedNode, setPickedNode] = useState<WorkflowNode | null>(null)
  const wrapRef = useRef<HTMLDivElement>(null)
  const editRef = useRef<HTMLDivElement>(null)
  const atRangeRef = useRef<Range | null>(null)
  const lastRawRef = useRef<string | null>(null)

  const buildHTML = useCallback(
    (raw: string): string => {
      if (!raw) return ''
      const re = new RegExp(VAR_REF_RE)
      let html = ''
      let last = 0
      let m: RegExpExecArray | null
      while ((m = re.exec(raw)) !== null) {
        if (m.index > last) {
          html += escapeHtml(raw.slice(last, m.index)).replace(/\n/g, '<br>')
        }
        const nd = upstreamNodes.find((n) => n.id === m![1])
        const nodeName = nd?.name ?? m![1].slice(0, 8)
        html +=
          `<span class="wf-varref-chip" contenteditable="false" data-ref="${encodeURIComponent(m[0])}">` +
          `<span class="wf-varref-chip-node">${escapeHtml(nodeName)}</span>` +
          `<span class="wf-varref-chip-sep">/</span>` +
          `<span class="wf-varref-chip-param">${escapeHtml(m[2])}</span>` +
          `</span>`
        last = re.lastIndex
      }
      if (last < raw.length) {
        html += escapeHtml(raw.slice(last)).replace(/\n/g, '<br>')
      }
      return html
    },
    [upstreamNodes],
  )

  const extractRaw = useCallback((el: HTMLElement): string => {
    let result = ''
    for (const child of Array.from(el.childNodes)) {
      if (child.nodeType === Node.TEXT_NODE) {
        result += (child.textContent ?? '').replace(/\u200B/g, '')
      } else if (child instanceof HTMLElement) {
        if (child.classList.contains('wf-varref-chip')) {
          result += decodeURIComponent(child.dataset.ref ?? '')
        } else if (child.tagName === 'BR') {
          result += '\n'
        } else if (child.tagName === 'DIV' || child.tagName === 'P') {
          if (result.length > 0 && !result.endsWith('\n')) result += '\n'
          result += extractRaw(child)
        } else {
          result += extractRaw(child)
        }
      }
    }
    return result
  }, [])

  useEffect(() => {
    if (!editRef.current) return
    if (value === lastRawRef.current) return
    lastRawRef.current = value
    editRef.current.innerHTML = buildHTML(value)
  }, [value, buildHTML])

  const syncToState = useCallback(() => {
    if (!editRef.current) return
    const raw = extractRaw(editRef.current)
    lastRawRef.current = raw
    onChange(raw)
  }, [extractRaw, onChange])

  const handleInput = useCallback(() => {
    syncToState()
    const sel = window.getSelection()
    if (sel?.isCollapsed && sel.rangeCount > 0) {
      const range = sel.getRangeAt(0)
      const textNode = range.startContainer
      if (textNode.nodeType === Node.TEXT_NODE) {
        const text = textNode.textContent ?? ''
        const pos = range.startOffset
        if (pos > 0 && text[pos - 1] === '@') {
          const r = document.createRange()
          r.setStart(textNode, pos - 1)
          r.setEnd(textNode, pos)
          atRangeRef.current = r
          setPickedNode(null)
          setShowPopup(true)
        }
      }
    }
  }, [syncToState])

  const handleKeyDown = useCallback(
    (e: React.KeyboardEvent) => {
      if (e.key === 'Escape' && showPopup) {
        setShowPopup(false)
        setPickedNode(null)
        e.preventDefault()
      }
      if (!multiline && e.key === 'Enter') {
        e.preventDefault()
      }
    },
    [showPopup, multiline],
  )

  const handlePaste = useCallback((e: React.ClipboardEvent) => {
    e.preventDefault()
    const text = e.clipboardData.getData('text/plain')
    document.execCommand('insertText', false, text)
  }, [])

  useEffect(() => {
    if (!showPopup) return
    const onClickOutside = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setShowPopup(false)
        setPickedNode(null)
      }
    }
    document.addEventListener('mousedown', onClickOutside)
    return () => document.removeEventListener('mousedown', onClickOutside)
  }, [showPopup])

  const insertRef = useCallback(
    (targetNode: WorkflowNode, paramName: string) => {
      if (!atRangeRef.current || !editRef.current) return
      const refStr = `{{${targetNode.id}.${paramName}}}`
      const sel = window.getSelection()
      if (!sel) return

      sel.removeAllRanges()
      sel.addRange(atRangeRef.current)
      atRangeRef.current.deleteContents()

      const chip = document.createElement('span')
      chip.className = 'wf-varref-chip'
      chip.contentEditable = 'false'
      chip.dataset.ref = encodeURIComponent(refStr)
      chip.innerHTML =
        `<span class="wf-varref-chip-node">${escapeHtml(targetNode.name)}</span>` +
        `<span class="wf-varref-chip-sep">/</span>` +
        `<span class="wf-varref-chip-param">${escapeHtml(paramName)}</span>`

      const range = sel.getRangeAt(0)
      range.insertNode(chip)

      const spacer = document.createTextNode('\u200B')
      chip.parentNode?.insertBefore(spacer, chip.nextSibling)

      const newRange = document.createRange()
      newRange.setStartAfter(spacer)
      newRange.collapse(true)
      sel.removeAllRanges()
      sel.addRange(newRange)

      atRangeRef.current = null
      setShowPopup(false)
      setPickedNode(null)
      syncToState()
      editRef.current.focus()
    },
    [syncToState],
  )

  const collectParams = (n: WorkflowNode) => {
    const params: { name: string; source: string; type?: string }[] = []
    for (const inp of n.inputs?.data ?? []) {
      if (inp.name) params.push({ name: inp.name, source: 'input' })
    }
    for (const out of n.outputs?.data ?? []) {
      if (out.name) params.push({ name: out.name, source: 'output', type: workflowOutputType(n, out) })
    }
    return params
  }

  return (
    <div ref={wrapRef} className="wf-varref-wrap">
      <div
        ref={editRef}
        className={`wf-varref-editable ${multiline ? 'wf-varref-editable--multi' : ''}`}
        contentEditable
        suppressContentEditableWarning
        data-placeholder={placeholder || '参数值，输入 @ 引用变量'}
        onInput={handleInput}
        onKeyDown={handleKeyDown}
        onPaste={handlePaste}
      />

      {showPopup && (
        <div className="wf-varref-popup">
          {!pickedNode ? (
            <>
              <div className="wf-varref-popup-title">选择节点</div>
              {upstreamNodes.length === 0 && (
                <div className="wf-varref-empty">无可用上游节点</div>
              )}
              {upstreamNodes.map((n) => (
                <button
                  key={n.id}
                  type="button"
                  className="wf-varref-item"
                  onClick={() => setPickedNode(n)}
                >
                  <span className="wf-varref-item-name">{n.name}</span>
                  <span className="wf-varref-item-slug">{n.slug}</span>
                </button>
              ))}
            </>
          ) : (
            <>
              <div className="wf-varref-popup-title">
                <button
                  type="button"
                  className="wf-varref-back"
                  onClick={() => setPickedNode(null)}
                >
                  ←
                </button>
                {pickedNode.name}
              </div>
              {collectParams(pickedNode).length === 0 && (
                <div className="wf-varref-empty">该节点无参数</div>
              )}
              {collectParams(pickedNode).map((p) => (
                <button
                  key={`${p.source}-${p.name}`}
                  type="button"
                  className="wf-varref-item"
                  onClick={() => insertRef(pickedNode, p.name)}
                >
                  <span className="wf-varref-item-name">{p.name}</span>
                  <span className={`wf-varref-item-badge wf-varref-item-badge--${p.source}`}>
                    {p.source === 'input' ? '输入' : p.type || '输出'}
                  </span>
                </button>
              ))}
            </>
          )}
        </div>
      )}
    </div>
  )
}

function ModelParamsPopoverTrigger({
  nodeId,
  modelParams,
  setNestedField,
  objectKey = 'model_params',
}: {
  nodeId: string
  modelParams: { temperature?: number; max_tokens?: number; top_p?: number; enable_thinking?: boolean }
  setNestedField: (obj: string, key: string, value: unknown) => void
  objectKey?: string
}) {
  const [open, setOpen] = useState(false)
  const wrapRef = useRef<HTMLDivElement>(null)

  useEffect(() => {
    setOpen(false)
  }, [nodeId])

  useEffect(() => {
    if (!open) return
    const onDoc = (e: MouseEvent) => {
      if (wrapRef.current && !wrapRef.current.contains(e.target as Node)) {
        setOpen(false)
      }
    }
    document.addEventListener('mousedown', onDoc)
    return () => document.removeEventListener('mousedown', onDoc)
  }, [open])

  return (
    <div className="wf-model-params-popover-wrap" ref={wrapRef}>
      <button
        type="button"
        className={`wf-model-params-icon-btn${open ? ' wf-model-params-icon-btn--open' : ''}`}
        onClick={() => setOpen((o) => !o)}
        title="模型参数"
        aria-expanded={open}
        aria-haspopup="dialog"
      >
        <svg
          width="16"
          height="16"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth="2"
          strokeLinecap="round"
          strokeLinejoin="round"
          aria-hidden
        >
          <path d="M12.22 2h-.44a2 2 0 0 0-2 2v.18a2 2 0 0 1-1 1.73l-.43.25a2 2 0 0 1-2 0l-.15-.08a2 2 0 0 0-2.73.73l-.22.38a2 2 0 0 0 .73 2.73l.15.1a2 2 0 0 1 1 1.72v.51a2 2 0 0 1-1 1.74l-.15.09a2 2 0 0 0-.73 2.73l.22.38a2 2 0 0 0 2.73.73l.15-.08a2 2 0 0 1 2 0l.43.25a2 2 0 0 1 1 1.73V20a2 2 0 0 0 2 2h.44a2 2 0 0 0 2-2v-.18a2 2 0 0 1 1-1.73l.43-.25a2 2 0 0 1 2 0l.15.08a2 2 0 0 0 2.73-.73l.22-.39a2 2 0 0 0-.73-2.73l-.15-.08a2 2 0 0 1-1-1.74v-.5a2 2 0 0 1 1-1.74l.15-.09a2 2 0 0 0 .73-2.73l-.22-.38a2 2 0 0 0-2.73-.73l-.15.08a2 2 0 0 1-2 0l-.43-.25a2 2 0 0 1-1-1.73V4a2 2 0 0 0-2-2z" />
          <circle cx="12" cy="12" r="3" />
        </svg>
      </button>
      {open ? (
        <div className="wf-model-params-popover" role="dialog" aria-label="模型参数">
          <div className="wf-model-params-popover-title">模型参数</div>
          <div className="form-group">
            <label>
              温度 <span className="text-muted">(0 ~ 1)</span>
            </label>
            <input
              type="number"
              min={0}
              max={1}
              step={0.1}
              value={modelParams.temperature ?? 0.7}
              onChange={(e) => {
                const v = parseFloat(e.target.value)
                setNestedField(
                  objectKey,
                  'temperature',
                  Math.min(1, Math.max(0, isNaN(v) ? 0.7 : v)),
                )
              }}
            />
          </div>
          <div className="form-group">
            <label>
              最大 Tokens <span className="text-muted">(1 ~ 128000)</span>
            </label>
            <input
              type="number"
              min={1}
              max={128000}
              step={1}
              value={modelParams.max_tokens ?? 4096}
              onChange={(e) => {
                const v = parseInt(e.target.value, 10)
                setNestedField(
                  objectKey,
                  'max_tokens',
                  Math.min(128000, Math.max(1, isNaN(v) ? 4096 : v)),
                )
              }}
            />
          </div>
          <div className="form-group">
            <label>
              Top P <span className="text-muted">(0 ~ 1)</span>
            </label>
            <input
              type="number"
              min={0}
              max={1}
              step={0.05}
              value={modelParams.top_p ?? 1}
              onChange={(e) => {
                const v = parseFloat(e.target.value)
                setNestedField(objectKey, 'top_p', Math.min(1, Math.max(0, isNaN(v) ? 1 : v)))
              }}
            />
          </div>
          <div className="form-group wf-model-params-popover-last">
            <label>思考模式</label>
            <div className="wf-model-params-toggle">
              <button
                type="button"
                role="switch"
                aria-checked={Boolean(modelParams.enable_thinking)}
                aria-label={`思考模式：${modelParams.enable_thinking ? '开启' : '关闭'}`}
                className={`kb-step2-switch ${modelParams.enable_thinking ? 'kb-step2-switch--on' : ''}`}
                onClick={() =>
                  setNestedField(objectKey, 'enable_thinking', !Boolean(modelParams.enable_thinking))
                }
              >
                <span className="kb-step2-switch-thumb" />
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  )
}

/* ------------------------------------------------------------------ */
/*  节点编辑面板                                                        */
/* ------------------------------------------------------------------ */

function NodeEditorPanel({
  node,
  imageNotice,
  failure,
  locating,
  nodeObjects,
  providers,
  workspaceId,
  graph,
  onUpdate,
  onAddAttachmentInput,
  onProvidersUpdated,
  onClose,
}: {
  node: WorkflowNode
  imageNotice: ReactNode
  failure?: NodeFailure
  locating: boolean
  nodeObjects: WorkflowNode[]
  providers: Provider[]
  workspaceId: string
  graph: WorkflowGraph
  onUpdate: (patch: Partial<WorkflowNode>, previousFile?: string, nextFile?: string) => void
  onAddAttachmentInput: () => void
  onProvidersUpdated: (list: Provider[]) => void
  onClose: () => void
}) {
  const slug = node.slug
  const invalidFieldRef = useRef<HTMLDivElement>(null)
  const fieldProps = (field: string) => failure?.field === field
    ? { ref: invalidFieldRef, 'data-wf-invalid': true }
    : {}

  useLayoutEffect(() => {
    const target = invalidFieldRef.current
    if (target) {
      const height = target.closest('.wf-editor-scroll')?.clientHeight ?? 0
      target.scrollIntoView({ block: target.offsetHeight > height ? 'start' : 'center' })
    }
  }, [failure, locating])

  const template = nodeObjects.find((t) => t.slug === slug)
  const nodeTypeLabel = workflowNodeTypeLabel(slug, template?.name)
  const builtInInputNames = new Set(slug === 'start' ? ['text', 'conversation_id'] : (template?.inputs?.data ?? []).map((p) => p.name))
  const builtInOutputNames = new Set((template?.outputs?.data ?? []).map((p) => p.name))

  const upstreamNodes = getUpstreamNodes(graph, node.id)
  const userPromptReaders = new Map<string, WorkflowNode>()
  const readerReferences = node.slug === 'llm' ? promptReaderReferences(node.user_prompt)
    .filter(ref => graph.nodes.find(source => source.id === ref.id)?.slug === 'file_read') : []
  if (node.slug === 'llm') {
    for (const field of ['text', 'images', 'files'] as const) {
      const selected = field === 'text' ? undefined : readerReferences.find(ref => ref.field === field)
      for (const reader of attachmentReaderChoices(graph, node.id, field)) {
        if (selected && selected.id !== reader.id) continue
        const previous = userPromptReaders.get(reader.id)
        const output = attachmentReaderOutputs(reader, node).find(item => item.name === field)
        if (!output) continue
        userPromptReaders.set(reader.id, { ...reader, inputs: undefined,
          outputs: { data: [...(previous?.outputs?.data ?? []), output] } })
      }
    }
  }
  const ordinaryPromptNodes = upstreamNodes.map(source => source.slug === 'file_read' ? {
    ...source, outputs: { data: (source.outputs?.data ?? []).filter(output =>
      output.name !== 'images' && output.name !== 'files' && !(source.operation !== 'extract' && output.name === 'text' && output.type === 'array')) },
  } : source)
  const userPromptNodes = new Map(ordinaryPromptNodes.map(source => [source.id, source]))
  for (const [id, reader] of userPromptReaders) {
    const ordinary = userPromptNodes.get(id)
    const outputs = ordinary?.outputs?.data ?? []
    userPromptNodes.set(id, { ...reader, inputs: ordinary?.inputs, outputs: {
      data: [...outputs, ...(reader.outputs?.data ?? []).filter(output => !outputs.some(item => item.name === output.name))],
    } })
  }

  const directDownstreamNodes = getDirectDownstreamNodes(graph, node.id)

  const [datasets, setDatasets] = useState<Dataset[]>([])
  const [dsPage, setDsPage] = useState(1)
  const [dsTotalPage, setDsTotalPage] = useState(1)
  const [dsLoading, setDsLoading] = useState(false)

  const loadDatasets = useCallback(
    async (page: number, append: boolean) => {
      if (!workspaceId) return
      setDsLoading(true)
      try {
        const res = await workspaceApi.getDatasets(workspaceId, page)
        const d = res.data.data
        const list = d?.datasets ?? []
        const pager: Pager | undefined = d?.pager as Pager | undefined
        setDatasets((prev) => {
          const merged = append ? [...prev, ...list] : list
          const seen = new Set<string>()
          return merged.filter((item) => {
            if (!item?.id || seen.has(item.id)) return false
            seen.add(item.id)
            return true
          })
        })
        setDsPage(pager?.CurrentPage ?? page)
        setDsTotalPage(pager?.TotalPage ?? 1)
      } catch {
        /* ignore */
      } finally {
        setDsLoading(false)
      }
    },
    [workspaceId],
  )

  useEffect(() => {
    if (slug === 'knowledge_base') {
      loadDatasets(1, false)
    }
  }, [slug, loadDatasets])

  const selectedDatabaseId = ((node as Record<string, unknown>).database_id as string) ?? ''

  useEffect(() => {
    if (slug !== 'knowledge_base' || !workspaceId) return
    if (!selectedDatabaseId) return
    if (datasets.some((ds) => ds.id === selectedDatabaseId)) return

    let cancelled = false
    const run = async () => {
      try {
        const { data } = await datasetApi.getProcessRule(workspaceId, selectedDatabaseId)
        const ds = data.data?.dataset
        if (cancelled || !ds?.id) return
        setDatasets((prev) => {
          if (prev.some((item) => item.id === ds.id)) return prev
          const fallbackName = ds.id.slice(0, 8)
          return [
            {
              id: ds.id,
              name: ds.name || fallbackName,
              workspace_id: ds.workspace_id || workspaceId,
              indexing_method: ds.indexing_method,
            },
            ...prev,
          ]
        })
      } catch {
        /* ignore */
      }
    }
    void run()
    return () => {
      cancelled = true
    }
  }, [slug, workspaceId, selectedDatabaseId, datasets])

  const currentLang = ((node as Record<string, unknown>).language as string) ?? 'python'
  const currentCode = ((node as Record<string, unknown>).code as string) ?? ''
  const [, setCodeDrafts] = useState<Record<string, string>>(() => ({
    [currentLang]: currentCode,
  }))

  const prevNodeIdRef = useRef(node.id)
  useEffect(() => {
    if (prevNodeIdRef.current !== node.id) {
      prevNodeIdRef.current = node.id
      const lang = ((node as Record<string, unknown>).language as string) ?? 'python'
      const code = ((node as Record<string, unknown>).code as string) ?? ''
      setCodeDrafts({ [lang]: code })
    }
  }, [node])

  const handleLanguageChange = useCallback(
    (newLang: string) => {
      setCodeDrafts((prev) => {
        const updated = { ...prev, [currentLang]: currentCode }
        const newCode = updated[newLang] ?? CODE_TEMPLATES[newLang] ?? ''
        onUpdate({ language: newLang, code: newCode })
        return updated
      })
    },
    [currentLang, currentCode, onUpdate],
  )

  const handleResetCode = useCallback(() => {
    const tpl = CODE_TEMPLATES[currentLang] ?? ''
    onUpdate({ code: tpl })
    setCodeDrafts((prev) => ({ ...prev, [currentLang]: tpl }))
  }, [currentLang, onUpdate])

  const isCodeNode = slug === 'code'
  const isStartNode = slug === 'start'
  const isFileReadNode = slug === 'file_read'
  const includesImages = isFileReadNode && fileReaderIncludes(node, 'images')
  const includesFiles = isFileReadNode && fileReaderIncludes(node, 'files')
  const legacyReader = isFileReadNode && node.operation !== 'extract'
  const readerInputNames: readonly string[] = fileReadOperation(fileReaderMode(node)).inputs
  const acceptsInput = (name: string) => !isFileReadNode ||
    legacyReader && (includesImages && name === 'ordinal' || includesFiles && readerInputNames.includes(name))
  const updateReaderKinds = (include_images: boolean, include_files: boolean) => {
    const patch = { include_images, include_files }
    onUpdate(legacyReader ? patch : { ...patch, outputs: { data: fileExtractOutputs({ ...node, ...patch }) } })
  }
  const readerSources = isFileReadNode ? attachmentStartSources(graph) : []
  const badReaderSource = !hasAttachmentInput(graph, node)
  const outputs = attachmentReaderOutputs(node)
  const isIntentRecognitionNode = slug === 'intent_recognition'
  const isKnowledgeBaseNode = slug === 'knowledge_base'
  const isMemoryWriteNode = slug === 'memory_write'
  const isMemoryReadNode = slug === 'memory_read'

  const [kbProviderKey, setKbProviderKey] = useState(0)
  const [kbEmbedMeta, setKbEmbedMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [kbRerankGroups, setKbRerankGroups] = useState<GroupedSelectGroup[]>([])
  const [kbRerankMeta, setKbRerankMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})

  useEffect(() => {
    if ((!isKnowledgeBaseNode && !isMemoryWriteNode) || !workspaceId) return
    let cancelled = false
    const run = async () => {
      try {
        const [embRes, rrRes] = await Promise.all([
          workspaceApi.getProviders(workspaceId, { model_type: 'text-embedding' }),
          workspaceApi.getProviders(workspaceId, { model_type: 'reranker' }),
        ])
        if (cancelled) return
        const embProviders = (embRes.data.data ?? []) as Provider[]
        const embMeta: Record<string, { providerId: string; modelName: string }> = {}
        embProviders.forEach((p) => {
          ;(p.models ?? []).forEach((m) => {
            if (m?.is_available !== false && m.model_type === 'text-embedding') {
              embMeta[m.id] = { providerId: p.id, modelName: m.model_name }
            }
          })
        })
        setKbEmbedMeta(embMeta)

        const rrProviders = (rrRes.data.data ?? []) as Provider[]
        const rrGroups: GroupedSelectGroup[] = rrProviders
          .filter((p) => p?.is_available !== false)
          .map((p) => ({
            key: p.id,
            title: providerLabel(p.provider_name),
            subtitle: p.remark || undefined,
            options:
              (p.models ?? [])
                .filter((m) => m?.is_available !== false && m.model_type === 'reranker')
                .map((m) => ({ value: m.id, label: m.model_name })) ?? [],
          }))
          .filter((g) => g.options.length > 0)
        const rrMeta: Record<string, { providerId: string; modelName: string }> = {}
        rrProviders.forEach((p) => {
          ;(p.models ?? []).forEach((m) => {
            if (m?.is_available !== false && m.model_type === 'reranker') {
              rrMeta[m.id] = { providerId: p.id, modelName: m.model_name }
            }
          })
        })
        setKbRerankGroups(rrGroups)
        setKbRerankMeta(rrMeta)
      } catch {
        if (!cancelled) {
          setKbEmbedMeta({})
          setKbRerankGroups([])
          setKbRerankMeta({})
        }
      }
    }
    void run()
    return () => {
      cancelled = true
    }
  }, [workspaceId, isKnowledgeBaseNode, isMemoryWriteNode, kbProviderKey])
  useEffect(() => {
    if (!isCodeNode) return
    const keys = parseCodeOutputKeys(currentLang, currentCode)
    const currentNames = (node.outputs?.data ?? []).map((o) => o.name)
    if (keys.join(',') === currentNames.join(',')) return
    onUpdate({
      outputs: { data: keys.map((k) => ({ name: k, type: node.outputs?.data?.find(o => o.name === k)?.type || 'string' })) },
    })
  }, [isCodeNode, currentLang, currentCode]) // eslint-disable-line react-hooks/exhaustive-deps

  const setField = (key: string, value: unknown) => onUpdate({ [key]: value })

  const setNestedField = (obj: string, key: string, value: unknown) => {
    const current = (node as Record<string, unknown>)[obj]
    onUpdate({ [obj]: { ...(current as Record<string, unknown>), [key]: value } })
  }

  const updateInput = (index: number, patch: Partial<WorkflowNodeInput>) => {
    const inputs = [...(node.inputs?.data ?? [])]
    const previous = inputs[index]
    const next = { ...previous, ...patch }
    if (isStartNode && patch.type !== undefined && isFileInputType(previous.type) !== isFileInputType(next.type)) {
      delete next.value
      if (isFileInputType(next.type)) delete next.required
    }
    inputs[index] = next
    const changedFile = isStartNode && isFileInputType(previous.type) &&
      (previous.name !== next.name || !isFileInputType(next.type))
    onUpdate({ inputs: { data: inputs } },
      changedFile ? previous.name : undefined, isFileInputType(next.type) ? next.name : undefined)
  }

  const addInput = () => {
    const inputs = [...(node.inputs?.data ?? []), { name: '', type: 'string', value: '' }]
    onUpdate({ inputs: { data: inputs } })
  }

  const removeInput = (index: number) => {
    const fields = node.inputs?.data ?? []
    const removed = fields[index]
    const inputs = fields.filter((_, i) => i !== index)
    onUpdate({ inputs: { data: inputs } }, isStartNode && isFileInputType(removed.type) ? removed.name : undefined)
  }

  const updateOutput = (index: number, patch: Partial<WorkflowNodeOutput>) => {
    const outputs = [...(node.outputs?.data ?? [])]
    outputs[index] = { ...outputs[index], ...patch }
    onUpdate({ outputs: { data: outputs } })
  }

  const addOutput = () => {
    const outputs = [...(node.outputs?.data ?? []), { name: '', type: 'string' }]
    onUpdate({ outputs: { data: outputs } })
  }

  const removeOutput = (index: number) => {
    const outputs = (node.outputs?.data ?? []).filter((_, i) => i !== index)
    onUpdate({ outputs: { data: outputs } })
  }

  const providerConfig = (node as Record<string, unknown>).provider_config as
    | { provider_id?: string; model_id?: string; provider_name?: string; model_name?: string }
    | undefined
  const summaryModel = (node as Record<string, unknown>).summary_model as
    | { provider_id?: string; model_id?: string; provider_name?: string; model_name?: string }
    | undefined
  const summaryModelParams = ((node as Record<string, unknown>).summary_model_params ?? {}) as {
    temperature?: number
    max_tokens?: number
    top_p?: number
    enable_thinking?: boolean
  }

  const modelParams = ((node as Record<string, unknown>).model_params ?? {}) as {
    temperature?: number
    max_tokens?: number
    top_p?: number
    enable_thinking?: boolean
  }

  const intentMatching = node.intent_matching ?? []

  return (
    <aside className="wf-editor-panel">
      <div className="wf-editor-header">
        <span className="wf-editor-title">{failure ? `编辑节点 · ${node.name || nodeTypeLabel}` : '编辑节点'}</span>
        <button type="button" className="wf-editor-close" onClick={onClose}>
          ×
        </button>
      </div>
      <div className="wf-editor-pinned">
        <div className="wf-editor-section wf-editor-node-type">
          {failure ? (
            <div className="wf-editor-error" role="status">
              <CircleAlert size={15} aria-hidden />
              <span>{failure.message}</span>
            </div>
          ) : (
            <>
              <div className="wf-editor-section-title">节点类型</div>
              <div className="wf-editor-node-type-value">{nodeTypeLabel}</div>
            </>
          )}
        </div>
      </div>
      <div className="wf-editor-scroll">
        <div className="wf-editor-section">
          <div className="wf-editor-section-title">基本信息</div>
          <div className="form-group">
            <label>节点名称</label>
            <input type="text" value={node.name} onChange={(e) => setField('name', e.target.value)} />
          </div>
          <div className="form-group">
            <label>描述</label>
            <input
              type="text"
              value={node.description}
              onChange={(e) => setField('description', e.target.value)}
            />
          </div>
        </div>

        {isStartNode && <div className="wf-editor-section">
          <div className="form-group">
            <ApiResponseMode settings={node} onChange={onUpdate} />
          </div>
        </div>}

        {(slug === 'llm' || slug === 'intent_recognition') && (
          <div className="wf-editor-section" {...fieldProps('provider_config')}>
            <div className="wf-editor-section-title">模型配置</div>
            <WorkspaceGroupedModelSelect
              workspaceId={workspaceId}
              providers={providers}
              modelType="llm"
              label="模型"
              placeholder="请选择模型"
              value={providerConfig}
              onChange={(next) =>
                onUpdate({
                  provider_config: { ...providerConfig, ...next },
                } as Partial<WorkflowNode>)
              }
              onProvidersUpdated={onProvidersUpdated}
              selectTrailing={
                <ModelParamsPopoverTrigger
                  nodeId={node.id}
                  modelParams={modelParams}
                  setNestedField={setNestedField}
                />
              }
            />
          </div>
        )}

        {/* LLM: 提示词 */}
        {slug === 'llm' && (
          <div className="wf-editor-section">
            <div className="wf-editor-section-title">提示词</div>
            <div className="form-group">
              <label>系统提示词</label>
              <VarRefInput
                multiline
                rows={3}
                value={((node as Record<string, unknown>).system_prompt as string) ?? ''}
                placeholder="输入系统提示词，输入 @ 引用变量"
                upstreamNodes={ordinaryPromptNodes.filter(source => !userPromptReaders.has(source.id) ||
                  (source.inputs?.data.length ?? 0) + (source.outputs?.data.length ?? 0) > 0)}
                onChange={(val) => setField('system_prompt', val)}
              />
            </div>
            <div className="form-group" {...fieldProps('user_prompt')}>
              <label>用户提示词</label>
              <VarRefInput
                multiline
                rows={3}
                value={((node as Record<string, unknown>).user_prompt as string) ?? ''}
                placeholder="输入用户提示词，输入 @ 引用变量"
                upstreamNodes={[...userPromptNodes.values()]}
                onChange={(val) => setField('user_prompt', val)}
              />
              {userPromptReaders.size > 0 && !readerReferences.length &&
                <small className="ci-hint">输入 @ 可选择文件读取节点的输出。</small>}
              {readerReferences.some(ref => ref.field === 'images') &&
                !providers.find(p => p.id === providerConfig?.provider_id)?.models?.find(m =>
                  m.id === providerConfig?.model_id)?.supports_vision &&
                <span role="alert">调试或发布前，请选择支持图片输入的模型。</span>}
              {imageNotice}
            </div>
          </div>
        )}

        {slug === 'llm' && (
          <div className="wf-editor-section" {...fieldProps('skill_bindings')}>
            <div className="wf-editor-section-title">技能</div>
            <SkillBindings
              key={`${workspaceId}:${node.id}`}
              workspaceId={workspaceId}
              bindings={node.skill_bindings ?? []}
              onChange={(skill_bindings) => onUpdate({ skill_bindings })}
              alwaysOnly
            />
          </div>
        )}

        {isIntentRecognitionNode && (
          <div className="wf-editor-section">
            <div className="wf-editor-section-title">意图识别</div>
            <div className="form-group">
              <label>系统提示词</label>
              <textarea
                rows={3}
                value={((node as Record<string, unknown>).system_prompt as string) ?? ''}
                onChange={(e) => setField('system_prompt', e.target.value)}
              />
            </div>
          </div>
        )}

        {/* Code: 代码配置 */}
        {slug === 'code' && (
          <div className="wf-editor-section">
            <div className="wf-editor-section-title">代码配置</div>
            <div className="form-group" {...fieldProps('language')}>
              <label htmlFor="wf-code-language">编程语言</label>
              <Select
                id="wf-code-language"
                value={currentLang}
                options={CODE_LANGUAGES}
                onChange={handleLanguageChange}
              />
            </div>
            <div className="form-group" {...fieldProps('code')}>
              <div className="wf-code-label-row">
                <label>代码</label>
                <button
                  type="button"
                  className="wf-code-reset-btn"
                  onClick={handleResetCode}
                  title="重置为默认模板"
                >
                  <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                    <path d="M3 12a9 9 0 1 1 3 6.36"/>
                    <polyline points="3 22 3 16 9 16"/>
                  </svg>
                  重置模板
                </button>
              </div>
              <CodeEditor
                language={currentLang}
                value={currentCode}
                onChange={(val) => setField('code', val)}
              />
            </div>
            <div className="form-group" {...fieldProps('timeout_seconds')}>
              <label>超时 (秒)</label>
              <input
                type="number"
                min={1}
                max={300}
                value={((node as Record<string, unknown>).timeout_seconds as number) ?? 30}
                onChange={(e) => setField('timeout_seconds', parseInt(e.target.value) || 30)}
              />
            </div>
          </div>
        )}

        {/* Knowledge Base: database_id */}
        {slug === 'knowledge_base' && (
          <div className="wf-editor-section">
            <div className="wf-editor-section-title">知识库配置</div>
            <div className="form-group">
              <label htmlFor="wf-database">知识库</label>
              <div className="wf-model-select-with-trailing">
                <div className="wf-model-select-with-trailing__select" {...fieldProps('database_id')}>
                  <Select
                    id="wf-database"
                    value={((node as Record<string, unknown>).database_id as string) ?? ''}
                    placeholder="请选择知识库"
                    options={datasets.map((ds) => ({ value: ds.id, label: ds.name }))}
                    hasMore={dsPage < dsTotalPage}
                    loadingMore={dsLoading}
                    onLoadMore={() => loadDatasets(dsPage + 1, true)}
                    onChange={async (val) => {
                      if (!val) {
                        onUpdate({
                          database_id: '',
                          retrieval_method: undefined,
                        } as Partial<WorkflowNode>)
                        return
                      }
                      if (!workspaceId) {
                        setField('database_id', val)
                        return
                      }
                      try {
                        const { data } = await datasetApi.getProcessRule(workspaceId, val)
                        const ds = data.data?.dataset as { retrieval_method?: unknown } | undefined
                        const rm = ds?.retrieval_method
                        const parsed = parseRetrievalMethodFromApi(
                          rm,
                          kbEmbedMeta,
                          kbRerankMeta,
                          DEFAULT_RETRIEVAL_METHOD,
                        )
                        onUpdate({
                          database_id: val,
                          retrieval_method: retrievalMethodPayloadToGoShape(parsed),
                        } as Partial<WorkflowNode>)
                      } catch {
                        setField('database_id', val)
                      }
                    }}
                  />
                </div>
                <div className="wf-model-select-with-trailing__trailing" {...fieldProps('retrieval_method')}>
                  <KnowledgeBaseRetrievalSettings
                    workspaceId={workspaceId}
                    databaseId={((node as Record<string, unknown>).database_id as string) ?? ''}
                    nodeId={node.id}
                    storedGo={(node as Record<string, unknown>).retrieval_method}
                    embeddingModelMeta={kbEmbedMeta}
                    rerankerGroups={kbRerankGroups}
                    rerankerModelMeta={kbRerankMeta}
                    onCommitRetrieval={(go) =>
                      onUpdate({ retrieval_method: go } as Partial<WorkflowNode>)
                    }
                    onReloadKbProviders={() => setKbProviderKey((k) => k + 1)}
                  />
                </div>
              </div>
            </div>
          </div>
        )}

        {slug === 'memory_write' && (
          <div className="wf-editor-section">
            <div className="wf-editor-section-title">记忆写入配置</div>
            <div className="form-group" {...fieldProps('summary_model')}>
              <WorkspaceGroupedModelSelect
                workspaceId={workspaceId}
                providers={providers}
                modelType="llm"
                label="摘要模型"
                placeholder="请选择用于短期压缩的模型"
                value={summaryModel}
                onChange={(next) =>
                  onUpdate({
                    summary_model: { ...summaryModel, ...next },
                  } as Partial<WorkflowNode>)
                }
                onProvidersUpdated={onProvidersUpdated}
                selectTrailing={
                  <ModelParamsPopoverTrigger
                    nodeId={node.id}
                    modelParams={summaryModelParams}
                    setNestedField={setNestedField}
                    objectKey="summary_model_params"
                  />
                }
              />
            </div>
            <div className="form-group" {...fieldProps('memory_layers')}>
              <label>系统开关</label>
              <div className="wf-memory-layer-grid" role="group" aria-label="记忆层级开关">
                {(
                  [
                    {
                      key: 'enable_short_term',
                      title: '短期记忆',
                      desc: '会话内精简记录与压缩摘要，用于近期上下文检索',
                      defaultOn: true,
                    },
                    {
                      key: 'enable_long_term',
                      title: '长期记忆',
                      desc: '跨会话核心事实，独立知识单元',
                      defaultOn: false,
                    },
                  ] as const
                ).map(({ key, title, desc, defaultOn }) => {
                  const on = Boolean((node as Record<string, unknown>)[key] ?? defaultOn)
                  return (
                    <div
                      key={key}
                      className={`wf-memory-layer-card${on ? ' wf-memory-layer-card--on' : ''}`}
                    >
                      <div className="wf-memory-layer-card__row">
                        <div className="wf-memory-layer-card__text">
                          <span className="wf-memory-layer-card__title">{title}</span>
                          <span className={`wf-memory-layer-card__badge${on ? ' wf-memory-layer-card__badge--on' : ''}`}>
                            {on ? '已启用' : '已关闭'}
                          </span>
                        </div>
                        <button
                          type="button"
                          role="switch"
                          aria-checked={on}
                          aria-label={`${title}：${on ? '开启' : '关闭'}`}
                          className={`kb-step2-switch ${on ? 'kb-step2-switch--on' : ''}`}
                          onClick={() => setField(key, !on)}
                        >
                          <span className="kb-step2-switch-thumb" />
                        </button>
                      </div>
                      <p className="wf-memory-layer-card__desc">{desc}</p>
                    </div>
                  )
                })}
              </div>
            </div>
          </div>
        )}

        {isMemoryReadNode && (
          <div className="wf-editor-section" {...fieldProps('retrieval_method')}>
            <div className="wf-editor-section-title">检索设置</div>
            <div className="form-group">
              <KnowledgeBaseRetrievalSettings
                workspaceId={workspaceId}
                databaseId=""
                requireDatabase={false}
                panelMode="inline"
                nodeId={node.id}
                storedGo={(node as Record<string, unknown>).retrieval_method}
                embeddingModelMeta={kbEmbedMeta}
                rerankerGroups={kbRerankGroups}
                rerankerModelMeta={kbRerankMeta}
                onCommitRetrieval={(go) =>
                  onUpdate({ retrieval_method: go } as Partial<WorkflowNode>)
                }
                onReloadKbProviders={() => setKbProviderKey((k) => k + 1)}
              />
            </div>
          </div>
        )}

        {isFileReadNode && <div className="wf-editor-section wf-reader-settings">
          <div className="wf-attachment-field" {...fieldProps('attachment_source')}>
            <span className="wf-editor-section-title">附件来源</span>
            {readerSources.length > 0 ? (
              <Select aria-label="附件来源" placeholder="请选择开始节点的文件参数"
                value={badReaderSource ? '' : node.attachment_source?.field ?? ''}
                options={readerSources.map(source => ({ value: source.field, label: attachmentCaption(graph, source) }))}
                onChange={field => onUpdate({ attachment_source: readerSources.find(source => source.field === field) })} />
            ) : (
              <button type="button" className="btn btn-secondary btn-sm"
                onClick={onAddAttachmentInput}>添加开始节点文件列表</button>
            )}
          </div>
          <div className="wf-reader-kinds" role="group" aria-label="附件类型" {...fieldProps('include_files')}>
            <span className="wf-editor-section-title">附件类型</span>
            <div className="wf-reader-kind-options">
              <Checkbox label="图片" checked={includesImages}
                disabled={includesImages && !includesFiles}
                onChange={include_images => updateReaderKinds(include_images, includesFiles)} />
              <Checkbox label="文件" checked={includesFiles}
                disabled={includesFiles && !includesImages}
                onChange={include_files => updateReaderKinds(includesImages, include_files)} />
            </div>
          </div>
          {!legacyReader && includesFiles && <p className="ci-hint">提取文件正文到 text，每个文件对应一项。没有文件时，提示词中的引用展开为空字符串。</p>}
          {!legacyReader && includesImages && <p className="ci-hint">通过 images 将图片传给视觉模型。</p>}
        </div>}

        {/* 输入参数 */}
        {(!isFileReadNode || legacyReader && (includesImages || includesFiles && readerInputNames.length > 0)) && <div className="wf-editor-section">
          <div className="wf-editor-list-header">
            <div className="wf-editor-section-title">输入参数</div>
            {!isFileReadNode && <button type="button" className="wf-editor-add-btn" onClick={addInput}>
              +
            </button>}
          </div>
          {!node.inputs?.data?.some(inp => acceptsInput(inp.name)) && (
            <p className="text-muted wf-editor-empty">暂无输入参数</p>
          )}
          {(node.inputs?.data ?? []).map((inp, i) => {
            if (!acceptsInput(inp.name)) return null
            const isStart = slug === 'start'
            const isFile = isStart && isFileInputType(inp.type)
            const isBuiltIn = isFileReadNode || (!isFile && builtInInputNames.has(inp.name) &&
              (!isStart || node.inputs?.data.findIndex(field => field.name === inp.name) === i))
            return (
              <div key={i} className="wf-editor-param-card" {...fieldProps(`inputs.${inp.name}`)}>
                <div className="wf-editor-param-row">
                  {isFile ? (
                    <input
                      key={inp.name}
                      type="text"
                      aria-label="文件参数名"
                      placeholder="参数名"
                      defaultValue={inp.name}
                      onBlur={event => {
                        const name = event.currentTarget.value.trim()
                        if (!name || /[.{}\s\p{Cc}]/u.test(name) || name === 'text' || name === 'conversation_id' ||
                          node.inputs?.data.some((field, index) => index !== i && field.name === name)) {
                          event.currentTarget.value = inp.name
                          if (name || inp.name) showToast('请输入有效且不重复的文件参数名。', 'error')
                        } else if (name !== inp.name) {
                          updateInput(i, { name })
                        }
                      }}
                      onKeyDown={event => {
                        if (!event.nativeEvent.isComposing && event.key === 'Enter') event.currentTarget.blur()
                      }}
                    />
                  ) : (
                    <input
                      type="text"
                      placeholder="参数名"
                      value={inp.name}
                      readOnly={isBuiltIn}
                      className={isBuiltIn ? 'wf-editor-readonly' : ''}
                      onChange={(event) => updateInput(i, { name: event.target.value })}
                    />
                  )}
                  <Select
                    aria-label={`输入参数 ${inp.name || i + 1} 的类型`}
                    className="wf-param-type"
                    value={inp.type}
                    options={isStart ? START_PARAM_TYPES : PARAM_TYPES}
                    disabled={isBuiltIn}
                    onChange={(type) => updateInput(i, { type })}
                  />
                  {isBuiltIn ? (
                    <span className="wf-editor-builtin-badge" title="内置参数，不可删除">内置</span>
                  ) : (
                    <button type="button" className="wf-editor-remove-btn" onClick={() => removeInput(i)}>
                      ×
                    </button>
                  )}
                </div>
                {!isStart && (
                  <div className="wf-editor-param-value">
                    {inp.type === 'bool' ? (
                      <Select
                        aria-label={`输入参数 ${inp.name || i + 1} 的值`}
                        value={String(inp.value ?? '')}
                        options={BOOLEAN_OPTIONS}
                        onChange={(value) => updateInput(i, { value: value === '' ? '' : value === 'true' })}
                      />
                    ) : (
                      <VarRefInput
                        value={
                          inp.type === 'array' || inp.type === 'object'
                            ? (typeof inp.value === 'string' ? inp.value : (inp.value != null ? JSON.stringify(inp.value) : ''))
                            : (inp.value != null ? String(inp.value) : '')
                        }
                        placeholder={
                          inp.type === 'array' ? '输入 JSON 数组，输入 @ 引用变量'
                          : inp.type === 'object' ? '输入 JSON 对象，输入 @ 引用变量'
                          : '参数值，输入 @ 引用变量'
                        }
                        multiline={inp.type === 'array' || inp.type === 'object'}
                        upstreamNodes={upstreamNodes}
                        onChange={(raw) => updateInput(i, { value: raw })}
                      />
                    )}
                  </div>
                )}
              </div>
            )
          })}
        </div>}

        {/* 意图识别：意图匹配列表（占据原「输出参数」区域） */}
        {isIntentRecognitionNode && (
          <div className="wf-editor-section" {...fieldProps('intent_matching')}>
            <div className="wf-editor-list-header">
              <div className="wf-editor-section-title">意图匹配列表</div>
              <button
                type="button"
                className="wf-editor-add-btn"
                onClick={() =>
                  setField('intent_matching', [...intentMatching, { intent: '', node_id: '' }])
                }
              >
                +
              </button>
            </div>
            {intentMatching.length === 0 && (
              <p className="text-muted wf-editor-empty">暂无匹配项，点击 + 添加</p>
            )}
            {intentMatching.map((item, i) => (
              <div key={i} className="wf-editor-param-row" {...fieldProps(`intent_matching.${i}`)}>
                <input
                  type="text"
                  placeholder="意图"
                  value={item.intent}
                  onChange={(e) => {
                    const next = [...intentMatching]
                    next[i] = { ...next[i], intent: e.target.value }
                    setField('intent_matching', next)
                  }}
                />
                <Select
                  aria-label={`意图 ${item.intent || i + 1} 的目标节点`}
                  value={item.node_id}
                  placeholder="选择目标节点"
                  options={directDownstreamNodes.map((n) => ({
                    value: n.id,
                    label: n.name,
                  }))}
                  onChange={(val) => {
                    const next = [...intentMatching]
                    next[i] = { ...next[i], node_id: val }
                    setField('intent_matching', next)
                  }}
                />
                <button
                  type="button"
                  className="wf-editor-remove-btn"
                  onClick={() => setField('intent_matching', intentMatching.filter((_, j) => j !== i))}
                >
                  ×
                </button>
              </div>
            ))}
          </div>
        )}

        {slug === 'output_message' && (
          <WorkflowReturnFields fields={node.return_fields ?? []} upstream={upstreamNodes}
            onChange={return_fields => onUpdate({ return_fields })} />
        )}

        {!isStartNode && !isIntentRecognitionNode && slug !== 'output_message' && (
        <div className="wf-editor-section">
          <div className="wf-editor-list-header">
            <div className="wf-editor-section-title">输出参数</div>
            {!isCodeNode && !isFileReadNode && (
              <button type="button" className="wf-editor-add-btn" onClick={addOutput}>
                +
              </button>
            )}
          </div>
          {isCodeNode && (
            <p className="text-muted wf-editor-empty" style={{ fontSize: '0.75rem' }}>
              根据代码 return 语句自动解析字段名，请选择实际返回类型
            </p>
          )}
          {outputs.length === 0 && !isCodeNode && (
            <p className="text-muted wf-editor-empty">暂无输出参数</p>
          )}
          {outputs.map((out, i) => {
            const isBuiltIn = isFileReadNode || builtInOutputNames.has(out.name)
            const isAutoDetected = isCodeNode
            const isReadOnly = isBuiltIn || isAutoDetected
            return (
              <div key={i} className="wf-editor-param-row wf-editor-output-row">
                <input
                  type="text"
                  placeholder="参数名"
                  value={out.name}
                  readOnly={isReadOnly}
                  className={isReadOnly ? 'wf-editor-readonly' : ''}
                  onChange={(e) => updateOutput(i, { name: e.target.value })}
                />
                <Select
                  aria-label={`输出参数 ${out.name || i + 1} 的类型`}
                  className={isFileReadNode ? 'wf-param-type wf-reader-type' : 'wf-param-type'}
                  value={out.type}
                  options={isFileReadNode ? [{ value: out.type, label: workflowOutputType(node, out) }] : PARAM_TYPES}
                  disabled={isBuiltIn}
                  onChange={(type) => updateOutput(i, { type })}
                />
                {isBuiltIn ? (
                  <span className="wf-editor-builtin-badge" title="内置参数，不可删除">内置</span>
                ) : isAutoDetected ? (
                  <span className="wf-editor-builtin-badge" title="从代码自动检测">自动</span>
                ) : (
                  <button type="button" className="wf-editor-remove-btn" onClick={() => removeOutput(i)}>
                    ×
                  </button>
                )}
              </div>
            )
          })}
        </div>
        )}
      </div>
    </aside>
  )
}

/* ------------------------------------------------------------------ */
/*  运行日志事件                                                        */
/* ------------------------------------------------------------------ */

function isVideoUrl(url: string): boolean {
  const u = url.split('?')[0].toLowerCase()
  return u.endsWith('.mp4') || u.endsWith('.webm') || u.endsWith('.ogg') || u.endsWith('.mov')
}

function parseStreamContent(text: string): { thinking: string | null; content: string; isThinking: boolean } {
  const idx = text.indexOf('<think>')
  if (idx === -1) return { thinking: null, content: text, isThinking: false }
  const afterTag = idx + 7
  const endIdx = text.indexOf('</think>', afterTag)
  const before = text.slice(0, idx)
  if (endIdx === -1) {
    const t = text.slice(afterTag).trimStart()
    return { thinking: t || null, content: before, isThinking: true }
  }
  const t = text.slice(afterTag, endIdx).trim()
  const after = text.slice(endIdx + 8).trimStart()
  return { thinking: t || null, content: before + after, isThinking: false }
}

export default function WorkflowDetail() {
  const { workspaceId, appId } = useParams()
  const { user } = useAuth()
  const { currentId } = useWorkspace()
  if (!user || currentId !== workspaceId) return null
  return <WorkflowEditor key={`${user.id}/${workspaceId}/${appId}`} workspaceId={workspaceId} appId={appId} />
}

function WorkflowEditor({ workspaceId, appId }: { workspaceId?: string; appId?: string }) {
  const APP_NAME_MAX_LEN = 30
  const APP_DESC_MAX_LEN = 200

  const navigate = useNavigate()

  const [graph, setGraph] = useState<WorkflowGraph | null>(null)
  const savedGraph = useRef<WorkflowGraph | null>(null)
  const [nodeObjects, setNodeObjects] = useState<WorkflowNode[]>([])
  const [providers, setProviders] = useState<Provider[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')

  const [pan, setPan] = useState({ x: 80, y: 80 })
  const canvasRef = useRef<HTMLDivElement>(null)
  const dockRef = useRef<HTMLDivElement>(null)

  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)

  const [showNodeDock, setShowNodeDock] = useState(false)
  const [contextMenu, setContextMenu] = useState<{ x: number; y: number; nodeId: string } | null>(null)

  const [saving, setSaving] = useState(false)
  const [publishing, setPublishing] = useState(false)
  const [running, setRunning] = useState(false)
  const runPending = useRef(false)
  useLayoutEffect(() => () => { runPending.current = false }, [])
  const [stopping, setStopping] = useState(false)
  const [currentRunId, setCurrentRunId] = useState('')
  const [runNodeEvents, setRunNodeEvents] = useState<WorkflowRunNode[]>([])
  const [runEdges, setRunEdges] = useState<WorkflowEdge[]>([])
  const [followRun, setFollowRun] = useState(false)
  const progress = useMemo(() => workflowProgress(runNodeEvents, runEdges), [runNodeEvents, runEdges])
  const [runFailures, setRunFailures] = useState(new Map<string, NodeFailure>())
  const [reveal, setReveal] = useState<{ id: string; explicit: boolean } | null>(null)
  const startInputRefs = useRef(new Map<string, HTMLInputElement>())
  const [runStreamText, setRunStreamText] = useState('')
  const [runFields, setRunFields] = useState<Record<string, unknown>>()
  const [runFinished, setRunFinished] = useState(false)
  const [runErrors, setRunErrors] = useState<string[]>([])
  const [expandedNodes, setExpandedNodes] = useState<Set<string>>(new Set())
  const [thinkExpanded, setThinkExpanded] = useState(true)
  const [showRunPanel, setShowRunPanel] = useState(false)
  const [runPanelFullscreen, setRunPanelFullscreen] = useState(false)
  const attachmentAccess = useDebugAttachmentAccess(workspaceId)
  const attachments = useAttachmentDraft(workspaceId ?? '', appId ?? '', 'debug', attachmentAccess.enabled, true, attachmentAccess.fileLimits)
  const attachmentCapabilities = useMemo(() => graph ? workflowAttachmentCapabilities(graph) : undefined, [graph])
  const fileInputs = useMemo(() => graph ? workflowFileInputs(graph) : [], [graph])
  const configuredForImages = attachmentCapabilities?.images === true
  const configuredForFiles = attachmentCapabilities?.files === true
  function fileAccess(field?: string) {
    const capabilities = graph && (!fileInputs.length || fileInputs.some(input => input.name === field))
      ? workflowAttachmentCapabilities(graph, field) : undefined
    return {
      images: attachmentAccess.enabled && capabilities?.images === true,
      files: !!attachmentAccess.fileLimits && capabilities?.files === true,
    }
  }
  const { images: acceptsImages, files: acceptsFiles } = fileAccess()
  const canAttach = acceptsImages || acceptsFiles
  function canUse(file: File, field?: string) {
    const access = fileAccess(field)
    return isImageFile(file) ? access.images : access.files
  }
  function selectFiles(files: File[], field?: string, single = false) {
    if (files.some(file => !canUse(file, field))) {
      return attachments.reportError('当前参数不接收所选附件，请检查文件读取节点。')
    }
    void attachments.append(files, field, single)
  }
  const orphanedAttachments = attachments.rows.filter(row => row.orphaned || (
    fileInputs.length ? !fileInputs.some(field => field.name === row.field) : !!row.field))
  const attachmentMismatch = attachments.rows.some(row => !canUse(row.file, row.field)) ||
    orphanedAttachments.length > 0 ||
    fileInputs.some(field => field.type === 'file' && attachments.rows.filter(row => !row.orphaned && row.field === field.name).length > 1)
  const runBusy = running || saving || attachments.uploading
  const [startInputs, setStartInputs] = useState<Record<string, string>>({})

  const [appMeta, setAppMeta] = useState<App | null>(null)
  const [editAppName, setEditAppName] = useState('')
  const [editAppDescription, setEditAppDescription] = useState('')
  const [savingAppEdit, setSavingAppEdit] = useState(false)
  const [editAppError, setEditAppError] = useState('')
  const [confirmDeleteApp, setConfirmDeleteApp] = useState(false)
  const [deletingApp, setDeletingApp] = useState(false)
  const [deleteAppError, setDeleteAppError] = useState('')
  const [activeNav, setActiveNav] = useState<'orchestration' | 'settings'>('orchestration')

  useEffect(() => {
    if (!showRunPanel) setRunPanelFullscreen(false)
  }, [showRunPanel])

  const modeRef = useRef<InteractionMode>('idle')
  const panStart = useRef({ x: 0, y: 0, panX: 0, panY: 0 })
  const dragRef = useRef({ nodeId: '', startX: 0, startY: 0, origX: 0, origY: 0 })
  const logsBodyRef = useRef<HTMLDivElement>(null)
  const prevIsThinking = useRef(false)
  const [connecting, setConnecting] = useState<ConnectingState | null>(null)

  const [, forceUpdate] = useState(0)
  const triggerRender = useCallback(() => forceUpdate((c) => c + 1), [])

  const nodeHeightsRef = useRef<Record<string, number>>({})
  const resizeObserversRef = useRef<Map<string, ResizeObserver>>(new Map())
  const nodeRefStable = useRef<Map<string, (el: HTMLDivElement | null) => void>>(new Map())
  const bindNodeLayoutRef = useRef<(id: string, el: HTMLDivElement | null) => void>(() => {})

  bindNodeLayoutRef.current = (id: string, el: HTMLDivElement | null) => {
    const prevRo = resizeObserversRef.current.get(id)
    if (prevRo) {
      prevRo.disconnect()
      resizeObserversRef.current.delete(id)
    }
    if (!el) {
      if (nodeHeightsRef.current[id] !== undefined) {
        delete nodeHeightsRef.current[id]
        triggerRender()
      }
      return
    }
    const measure = () => {
      const h = el.offsetHeight
      if (nodeHeightsRef.current[id] !== h) {
        nodeHeightsRef.current[id] = h
        triggerRender()
      }
    }
    measure()
    const ro = new ResizeObserver(measure)
    ro.observe(el)
    resizeObserversRef.current.set(id, ro)
  }

  const getNodeRef = useCallback((id: string) => {
    let cb = nodeRefStable.current.get(id)
    if (!cb) {
      cb = (el: HTMLDivElement | null) => bindNodeLayoutRef.current(id, el)
      nodeRefStable.current.set(id, cb)
    }
    return cb
  }, [])

  useEffect(() => {
    return () => {
      for (const ro of resizeObserversRef.current.values()) ro.disconnect()
      resizeObserversRef.current.clear()
    }
  }, [])

  const wfConvStorageKey =
    workspaceId && appId ? `floqex-wf-conv:${workspaceId}:${appId}` : null

  const initStartInputs = useCallback(
    (g: WorkflowGraph) => {
      const startNode = g.nodes.find((n) => n.slug === 'start')
      const fields =
        startNode?.inputs?.data?.length
          ? startNode.inputs.data
          : startNode?.outputs?.data ?? []
      if (fields.length === 0) return
      const init: Record<string, string> = Object.fromEntries(fields.map(o => [
        o.name, o.name === 'conversation_id' || o.value == null ? '' : typeof o.value === 'string' ? o.value : JSON.stringify(o.value),
      ]))
      if (wfConvStorageKey && 'conversation_id' in init) {
        try {
          const stored = localStorage.getItem(wfConvStorageKey)
          if (stored) init.conversation_id = stored
        } catch {
          /* ignore */
        }
      }
      setStartInputs(init)
    },
    [wfConvStorageKey],
  )

  useEffect(() => {
    if (!workspaceId || !appId) return
    const load = async () => {
      setLoading(true)
      setError('')
      try {
        const [drawsRes, nodesRes, providersRes, appRes] = await Promise.all([
          workflowApi.getDraws(workspaceId, appId),
          workflowApi.getNodeObjects(),
          workspaceApi.getProviders(workspaceId, { model_type: 'llm' }),
          workspaceApi.getApp(workspaceId, appId),
        ])
        const appData = appRes.data.data
        if (appData) setAppMeta(appData)
        const drawsData = drawsRes.data.data
        if (drawsData?.graph) {
          const g = migrateLegacyStartNodeFields(drawsData.graph)
          g.nodes = g.nodes.map((n, i) => ({
            ...n,
            position: n.position ?? { x: 100 + i * 300, y: 100 + i * 120 },
          }))
          const migrated = migrateWorkflowAttachments(g, nodesRes.data.data?.find(node => node.slug === 'file_read'))
          savedGraph.current = g
          setGraph(migrated)
          initStartInputs(migrated)
        }
        if (nodesRes.data.data) {
          setNodeObjects(nodesRes.data.data)
        }
        if (Array.isArray(providersRes.data.data)) {
          setProviders(providersRes.data.data)
        }
      } catch (err) {
        setError(getApiErrorMessage(err, '加载工作流失败'))
      } finally {
        setLoading(false)
      }
    }
    load()
  }, [workspaceId, appId, initStartInputs])

  const streamParsed = useMemo(() => parseStreamContent(runStreamText), [runStreamText])

  useEffect(() => {
    if (prevIsThinking.current && !streamParsed.isThinking) {
      setThinkExpanded(false)
    }
    prevIsThinking.current = streamParsed.isThinking
  }, [streamParsed.isThinking])

  useEffect(() => {
    const el = logsBodyRef.current
    if (el) el.scrollTop = el.scrollHeight
  }, [runNodeEvents, runStreamText, runErrors, runFinished, runFailures, showRunPanel])

  const selectedNode = graph?.nodes.find((n) => n.id === selectedNodeId) ?? null

  // 快速节点的开始与结束可能在同一次渲染中到达，仍要能看到最后经过的节点。
  const latest = progress.current ?? runNodeEvents[runNodeEvents.length - 1]
  const followId = followRun && (running || runFinished) ? latest?.node_id : undefined
  useLayoutEffect(() => {
    const canvas = canvasRef.current
    if (!canvas || !followId || runPanelFullscreen || reveal) return
    const pos = graph?.nodes.find((node) => node.id === followId)?.position
    if (!pos) return
    const ensureVisible = () => {
      if (modeRef.current !== 'idle') return
      const { clientWidth: width, clientHeight: height } = canvas
      if (!width || !height) return
      const nodeHeight = nodeHeightsRef.current[followId] ?? NODE_H
      const dock = dockRef.current
      const dockRight = dock ? dock.offsetLeft + dock.offsetWidth : 0
      const dockBottom = dock ? dock.offsetTop + dock.offsetHeight : 0
      setPan((prev) => {
        const left = pos.x + prev.x
        const top = pos.y + prev.y
        const x = left < 16 || left + NODE_W > width - 16 ? Math.round((width - NODE_W) / 2 - pos.x) : prev.x
        const inset = pos.x + x < dockRight + 12 ? dockBottom : 0
        const y = top < inset + 12 || top + nodeHeight > height - 12
          ? Math.round(inset + Math.max(8, (height - inset - nodeHeight) / 2) - pos.y)
          : prev.y
        return x === prev.x && y === prev.y ? prev : { x, y }
      })
    }
    ensureVisible()
    if (!running) return
    const observer = new ResizeObserver(ensureVisible)
    observer.observe(canvas)
    return () => observer.disconnect()
  }, [followId, running, graph, activeNav, runPanelFullscreen, reveal])

  const activeFailures = new Map<string, NodeFailure>()
  const startFailures = new Map<string, NodeFailure>()
  for (const node of graph?.nodes ?? []) {
    const failure = runFailures.get(node.id)
    if (!failure || !isFailureCurrent(failure, node, startInputs)) continue
    activeFailures.set(node.id, failure)
    if (failure.startInput) startFailures.set(failure.startInput, failure)
  }

  function locateFailure(id: string) {
    const input = activeFailures.get(id)?.startInput
    setShowNodeDock(false)
    setRunPanelFullscreen(false)
    if (input) setShowRunPanel(true)
    setSelectedNodeId(input && window.matchMedia('(max-width: 820px)').matches ? null : id)
    setReveal({ id, explicit: true })
  }

  // 等运行面板和编辑器完成布局后，再按画布实际可见区域定位。
  useLayoutEffect(() => {
    const canvas = canvasRef.current
    if (!reveal || !canvas || runPanelFullscreen) return
    setReveal(null)
    const { id, explicit } = reveal
    const pos = graph?.nodes.find((node) => node.id === id)?.position
    if (!pos) return
    const width = canvas.clientWidth
    const height = canvas.clientHeight
    const nodeHeight = nodeHeightsRef.current[id] ?? NODE_H
    const input = runFailures.get(id)?.startInput
    const source = input && graph?.nodes.find((node) => node.slug === 'start')
    let left = pos.x
    let right = pos.x + NODE_W
    if (source && source.position && Math.abs(source.position.x - pos.x) + NODE_W <= width - 32) {
      left = Math.min(left, source.position.x)
      right = Math.max(right, source.position.x + NODE_W)
    }
    const y = pos.y + pan.y
    if (explicit || left + pan.x < 12 || right + pan.x > width - 12 || y < 12 || y + nodeHeight > height - 12) {
      setPan({
        x: Math.round((width - left - right) / 2),
        y: Math.round((height - nodeHeight) / 2 - pos.y),
      })
    }
    if (explicit && input) startInputRefs.current.get(input)?.focus()
  }, [reveal, graph, pan, runFailures, runPanelFullscreen, activeNav])

  const updateAttachmentField = attachments.updateField
  const updateSelectedNode = useCallback(
    (patch: Partial<WorkflowNode>, previousFile?: string, nextFile?: string) => {
      if (!selectedNodeId) return
      if (previousFile !== undefined) updateAttachmentField(previousFile, nextFile)
      setGraph(current => current && updateWorkflowNode(current, selectedNodeId, patch, previousFile, nextFile))
    },
    [selectedNodeId, updateAttachmentField],
  )

  const handleAddNode = useCallback(
    (template: WorkflowNode) => {
      if (!graph) return
      const rect = canvasRef.current?.getBoundingClientRect()
      const cx = rect ? rect.width / 2 : 400
      const cy = rect ? rect.height / 2 : 300
      const newNode: WorkflowNode = {
        ...structuredClone(template),
        id: crypto.randomUUID(),
        ...(template.slug === 'file_read' && {
          attachment_source: attachmentStartSource(graph), operation: 'extract', include_images: true, include_files: true,
          inputs: { data: [] }, outputs: { data: [{ name: 'text', type: 'array' }, { name: 'images', type: 'array' }] },
          name: fileReaderName(new Set(graph.nodes.map(node => node.name))),
        }),
        position: {
          x: Math.round((cx - pan.x) / GRID_SIZE) * GRID_SIZE,
          y: Math.round((cy - pan.y) / GRID_SIZE) * GRID_SIZE,
        },
      }
      setGraph({ ...graph, nodes: [...graph.nodes, newNode] })
      setShowNodeDock(false)
      setSelectedNodeId(newNode.id)
    },
    [graph, pan],
  )

  const canDeleteNode = useCallback(
    (nodeId: string) => {
      const node = graph?.nodes.find((n) => n.id === nodeId)
      return !!node && node.slug !== 'start' && node.slug !== 'end'
    },
    [graph],
  )

  const handleDeleteNode = useCallback(
    (nodeId: string) => {
      if (!graph || !canDeleteNode(nodeId)) return
      setGraph({
        ...graph,
        nodes: graph.nodes.filter((n) => n.id !== nodeId),
        edges: graph.edges.filter(
          (e) => e.from_node_id !== nodeId && e.to_node_id !== nodeId,
        ),
      })
      if (selectedNodeId === nodeId) setSelectedNodeId(null)
    },
    [graph, selectedNodeId, canDeleteNode],
  )

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (!selectedNodeId) return
      if (e.key !== 'Backspace' && e.key !== 'Delete') return
      const target = e.target
      if (target instanceof HTMLElement && (
        target.isContentEditable || target.closest('input, textarea, [role="combobox"], [role="listbox"]')
      )) return
      if (canDeleteNode(selectedNodeId)) {
        e.preventDefault()
        handleDeleteNode(selectedNodeId)
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [selectedNodeId, handleDeleteNode, canDeleteNode])

  const handleNodeContextMenu = useCallback(
    (e: React.MouseEvent, nodeId: string) => {
      e.preventDefault()
      e.stopPropagation()
      setSelectedNodeId(nodeId)
      if (!canDeleteNode(nodeId)) {
        setContextMenu(null)
        return
      }
      setContextMenu({ x: e.clientX, y: e.clientY, nodeId })
    },
    [canDeleteNode],
  )

  useEffect(() => {
    if (!contextMenu) return
    const dismiss = () => setContextMenu(null)
    window.addEventListener('click', dismiss)
    window.addEventListener('contextmenu', dismiss)
    window.addEventListener('scroll', dismiss, true)
    return () => {
      window.removeEventListener('click', dismiss)
      window.removeEventListener('contextmenu', dismiss)
      window.removeEventListener('scroll', dismiss, true)
    }
  }, [contextMenu])

  const handleCanvasMouseDown = useCallback(
    (e: React.MouseEvent) => {
      setFollowRun(false)
      const target = e.target as HTMLElement

      const outputPort = target.closest('[data-port-out]') as HTMLElement | null
      if (outputPort) {
        const nodeId = outputPort.getAttribute('data-port-out')!
        const node = graph?.nodes.find((n) => n.id === nodeId)
        if (node?.position) {
          modeRef.current = 'connect'
          const rect = canvasRef.current!.getBoundingClientRect()
          const fromH = nodeHeightsRef.current[nodeId] ?? NODE_H
          setConnecting({
            fromNodeId: nodeId,
            startX: portOutCenterX(node.position.x),
            startY: portCenterY(node.position.y, fromH),
            mouseX: e.clientX - rect.left - pan.x,
            mouseY: e.clientY - rect.top - pan.y,
          })
        }
        e.stopPropagation()
        e.preventDefault()
        return
      }

      const nodeEl = target.closest('.wf-node') as HTMLElement | null
      if (nodeEl) {
        const nodeId = nodeEl.getAttribute('data-node-id')
        if (nodeId) {
          const node = graph?.nodes.find((n) => n.id === nodeId)
          if (node?.position) {
            modeRef.current = 'drag-node'
            dragRef.current = {
              nodeId,
              startX: e.clientX,
              startY: e.clientY,
              origX: node.position.x,
              origY: node.position.y,
            }
            setSelectedNodeId(nodeId)
          }
        }
        e.stopPropagation()
        e.preventDefault()
        return
      }

      modeRef.current = 'pan'
      panStart.current = { x: e.clientX, y: e.clientY, panX: pan.x, panY: pan.y }
      setSelectedNodeId(null)
    },
    [pan, graph],
  )

  useEffect(() => {
    const handleMove = (e: MouseEvent) => {
      if (modeRef.current === 'pan') {
        setPan({
          x: panStart.current.panX + (e.clientX - panStart.current.x),
          y: panStart.current.panY + (e.clientY - panStart.current.y),
        })
        return
      }
      if (modeRef.current === 'drag-node' && graph) {
        const d = dragRef.current
        const dx = e.clientX - d.startX
        const dy = e.clientY - d.startY
        const node = graph.nodes.find((n) => n.id === d.nodeId)
        if (node) {
          node.position = { x: d.origX + dx, y: d.origY + dy }
          triggerRender()
        }
        return
      }
      if (modeRef.current === 'connect' && canvasRef.current) {
        const rect = canvasRef.current.getBoundingClientRect()
        setConnecting((prev) =>
          prev
            ? { ...prev, mouseX: e.clientX - rect.left - pan.x, mouseY: e.clientY - rect.top - pan.y }
            : null,
        )
      }
    }

    const handleUp = (e: MouseEvent) => {
      if (modeRef.current === 'connect' && connecting && graph) {
        const target = e.target as HTMLElement
        const inputPort = target.closest('[data-port-in]') as HTMLElement | null
        if (inputPort) {
          const toNodeId = inputPort.getAttribute('data-port-in')!
          if (toNodeId !== connecting.fromNodeId) {
            const exists = graph.edges.some(
              (edge) => edge.from_node_id === connecting.fromNodeId && edge.to_node_id === toNodeId,
            )
            if (!exists && createsWorkflowCycle(graph, connecting.fromNodeId, toNodeId)) {
              showToast('该连线会使节点循环依赖，请检查流程连线和附件来源。', 'error')
            } else if (!exists) {
              setGraph({
                ...graph,
                edges: [...graph.edges, { from_node_id: connecting.fromNodeId, to_node_id: toNodeId }],
              })
            }
          }
        }
        setConnecting(null)
      }
      modeRef.current = 'idle'
    }

    window.addEventListener('mousemove', handleMove)
    window.addEventListener('mouseup', handleUp)
    return () => {
      window.removeEventListener('mousemove', handleMove)
      window.removeEventListener('mouseup', handleUp)
    }
  }, [graph, connecting, pan, triggerRender])

  /* ---------- 删除边 ---------- */

  const removeEdge = useCallback(
    (fromId: string, toId: string) => {
      if (!graph) return
      setGraph({
        ...graph,
        edges: graph.edges.filter((e) => !(e.from_node_id === fromId && e.to_node_id === toId)),
      })
    },
    [graph],
  )

  /* ---------- 保存工作流 ---------- */

  const handleSave = async (beforeRun = false): Promise<boolean> => {
    if (!workspaceId || !appId || !graph || saving) return false
    setSaving(true)
    try {
      const badAttachment = workflowAttachmentError(graph)
      if (badAttachment) throw new Error(badAttachment)
      const payload = typedReturnFields(graph)
      const { data } = await workflowApi.saveDraws(workspaceId, appId, payload, true)
      if (!sameAttachmentNodes(payload, data.data?.graph)) {
        throw new Error('附件来源设置未完整保存，请刷新并检查服务版本')
      }
      if (!sameReturnFields(payload, data.data?.graph)) {
        throw new Error('输出消息的返回字段未完整保存，请刷新并检查服务版本')
      }
      const saved = data.data?.graph?.nodes.find(n => n.slug === 'start')
      if (!sameResponseMode(saved, graph.nodes.find(n => n.slug === 'start'))) {
        throw new Error('开始节点的 API 响应方式未保存，请重新加载后重试')
      }
      savedGraph.current = graph
      if (!beforeRun) showToast('保存成功', 'success')
      return true
    } catch (err) {
      setRunErrors((prev) => [...prev, `[保存失败] ${getApiErrorMessage(err, '保存失败')}`])
      setShowRunPanel(true)
      return false
    } finally {
      setSaving(false)
    }
  }

  /* ---------- 运行工作流 ---------- */

  const handleRun = async () => {
    if (!workspaceId || !appId || !graph || runPending.current || runBusy || publishing) return
    if (attachments.blocked || attachmentMismatch) {
      setShowRunPanel(true)
      return
    }
    let inputs
    try {
      inputs = workflowDebugInputs(graph, startInputs, attachments.rows.length > 0)
    } catch (err) {
      setRunErrors([(err as Error).message])
      setShowRunPanel(true)
      return
    }
    // Keep one attempt across saving the graph, uploading and reading the stream.
    // Changing editor unmounts this instance and invalidates the pending attempt.
    runPending.current = true
    const saved = await handleSave(true)
    if (!saved || !runPending.current) {
      runPending.current = false
      return
    }
    setShowRunPanel(true)
    const prepared = attachments.rows.length ? await attachments.prepare() : { refs: undefined }
    if (!prepared || !runPending.current) {
      runPending.current = false
      return
    }
    setRunFailures(new Map())
    setReveal(null)
    setRunEdges(graph.edges)
    setFollowRun(true)
    setShowNodeDock(false)
    if (window.matchMedia('(max-width: 820px)').matches) setSelectedNodeId(null)
    setRunning(true)
    setStopping(false)
    setCurrentRunId('')
    setRunNodeEvents([])
    setRunStreamText('')
    setRunFinished(false)
    setRunFields(undefined)
    setRunErrors([])
    setExpandedNodes(new Set())
    setThinkExpanded(true)
    prevIsThinking.current = false
    try {
      const response = await workflowApi.runWorkflow(workspaceId, appId, inputs, prepared.refs)
      let events: WorkflowRunNode[] = []
      const result = await consumeWorkflowStream(response, {
        onStart: setCurrentRunId,
        onFields: setRunFields,
        onNodes: (nodes) => {
          events = nodes
          setRunNodeEvents(nodes)
        },
        onMessage: (chunk) => setRunStreamText((prev) => prev + chunk),
        onConversation: (cid) => {
          if (!runPending.current) return
          setStartInputs((prev) => ({ ...prev, conversation_id: cid }))
          if (wfConvStorageKey) {
            try {
              localStorage.setItem(wfConvStorageKey, cid)
            } catch {
              /* 本地存储不可用时仍保留当前对话。 */
            }
          }
        },
      })
      if (result.status === 'succeeded') {
        attachments.reset()
        setRunFinished(true)
        return
      }
      attachments.requireReupload()
      if (result.status === 'failed') {
        const failures = getNodeFailures(events, graph, startInputs)
        const first = failures.values().next().value
        if (first) {
          setRunFailures(failures)
          setReveal({ id: first.node.id, explicit: false })
          // 节点错误已在日志卡片显示，保留独立的工作流级错误。
          const repeated = events.some(({ node_id, error }) => failures.has(node_id) && error &&
            (result.detail === error || result.detail === `node ${node_id} failed: ${error}`))
          if (repeated) return
        }
      }
      const message = result.detail ? `${result.message}（${result.detail}）` : result.message
      setRunErrors((prev) => [...prev, message])
    } catch {
      attachments.requireReupload()
      setRunErrors((prev) => [...prev, '无法连接工作流服务，请重试'])
    } finally {
      runPending.current = false
      setRunning(false)
      setStopping(false)
      setCurrentRunId('')
    }
  }

  const handleStopRun = async () => {
    if (!workspaceId || !appId || !currentRunId || stopping || !running) return
    setStopping(true)
    try {
      await workflowApi.stopWorkflowRun(workspaceId, appId, currentRunId)
    } catch (err) {
      setRunErrors((prev) => [...prev, getApiErrorMessage(err, '结束运行失败')])
      setStopping(false)
    }
  }

  const handlePublish = async () => {
    if (!workspaceId || !appId || !graph || publishing || saving) return
    setPublishing(true)
    try {
      if (graph !== savedGraph.current && !await handleSave(true)) return
      const { data } = await workflowApi.releaseWorkflow(workspaceId, appId)
      return data.data ?? {}
    } catch {
      // API 拦截器已统一弹错，避免重复提示两次
    } finally {
      setPublishing(false)
    }
  }

  const handleSaveAppMeta = useCallback(async () => {
    if (!workspaceId || !appId) return
    const name = editAppName.trim()
    const description = editAppDescription.trim()
    if (!name) {
      setEditAppError('名称为必填项')
      return
    }
    if (name.length > APP_NAME_MAX_LEN) {
      setEditAppError(`名称不能超过 ${APP_NAME_MAX_LEN} 字`)
      return
    }
    if (description.length > APP_DESC_MAX_LEN) {
      setEditAppError(`描述不能超过 ${APP_DESC_MAX_LEN} 字`)
      return
    }
    setSavingAppEdit(true)
    setEditAppError('')
    try {
      const { data } = await workspaceApi.updateApp(workspaceId, appId, {
        name,
        description,
      })
      if (data.data) setAppMeta(data.data)
    } catch (err) {
      setEditAppError(getApiErrorMessage(err, '保存失败'))
    } finally {
      setSavingAppEdit(false)
    }
  }, [workspaceId, appId, editAppName, editAppDescription, APP_NAME_MAX_LEN, APP_DESC_MAX_LEN])

  const confirmDeleteAppAction = useCallback(async () => {
    if (!workspaceId || !appId) return
    setDeletingApp(true)
    setDeleteAppError('')
    try {
      const { data } = await workspaceApi.deleteApp(workspaceId, appId)
      if (data.status === 0) {
        setConfirmDeleteApp(false)
        try {
          const key = `floqex-wf-conv:${workspaceId}:${appId}`
          localStorage.removeItem(key)
        } catch {
          /* ignore */
        }
        navigate('/apps')
      }
    } catch (e) {
      setConfirmDeleteApp(false)
      setDeleteAppError(getApiErrorMessage(e, '删除智能体失败'))
    } finally {
      setDeletingApp(false)
    }
  }, [workspaceId, appId, navigate])

  const handleNavChange = useCallback(
    (nav: 'orchestration' | 'settings') => {
      setActiveNav(nav)
      if (nav === 'settings' && appMeta) {
        setEditAppName(appMeta.name)
        setEditAppDescription(appMeta.description ?? '')
        setEditAppError('')
      }
    },
    [appMeta],
  )

  if (loading) {
    return (
      <div className="wf-page">
        <div className="wf-workspace">
          <aside className="wf-nav" aria-label="工作流导航">
            <Link to="/apps" className="back-link wf-nav-back">
              ← 返回智能体
            </Link>
          </aside>
          <div className="wf-main">
            <div className="wf-toolbar wf-toolbar--actions-only" />
            <p className="wf-loading">加载中...</p>
          </div>
        </div>
      </div>
    )
  }

  if (error) {
    return (
      <div className="wf-page">
        <div className="wf-workspace">
          <aside className="wf-nav" aria-label="工作流导航">
            <Link to="/apps" className="back-link wf-nav-back">
              ← 返回智能体
            </Link>
          </aside>
          <div className="wf-main">
            <div className="wf-toolbar wf-toolbar--actions-only" />
            <div className="error-msg" style={{ padding: '1rem' }}>
              {error}
            </div>
          </div>
        </div>
      </div>
    )
  }

  const nodes = graph?.nodes ?? []
  const edges = graph?.edges ?? []

  const nodePositionMap: Record<string, { x: number; y: number }> = {}
  const intentLabels = new Map<string, string>()
  nodes.forEach((n) => {
    nodePositionMap[n.id] = n.position ?? { x: 0, y: 0 }
    if (n.slug === 'intent_recognition' && Array.isArray(n.intent_matching)) {
      for (const item of n.intent_matching) {
        if (item?.node_id && item.intent) intentLabels.set(`${n.id}:${item.node_id}`, item.intent)
      }
    }
  })

  const startNode = nodes.find((n) => n.slug === 'start')
  const startRunFields =
    startNode?.inputs?.data?.length
      ? startNode.inputs.data
      : startNode?.outputs?.data ?? []
  const startPanelOutputs = startRunFields.filter((o) => o.name !== 'conversation_id' && !isFileInputType(o.type))
  const showConversationReset = startRunFields.some((o) => o.name === 'conversation_id')

  const cursorStyle =
    modeRef.current === 'pan' ? 'grabbing' : modeRef.current === 'drag-node' ? 'grabbing' : 'grab'

  return (
    <div
      className={`wf-page${showRunPanel ? ' wf-page--run-dock' : ''}${showRunPanel && runPanelFullscreen ? ' wf-page--run-dock-fullscreen' : ''}`}
    >
      <div className="wf-workspace">
        <aside className="wf-nav" aria-label="工作流导航">
          <Link to="/apps" className="back-link wf-nav-back">
            ← 返回智能体
          </Link>
          <div className="wf-nav-brand">
            <span className="wf-nav-brand-type">{appModeTypeLabel(appMeta?.mode)}</span>
            <div className="wf-nav-brand-icon">
              {appMeta?.mode === 'normal' ? <NormalAppNavIcon /> : <WorkflowAppToolbarIcon />}
            </div>
            <div className="wf-nav-brand-title-row">
              <h1 className="wf-nav-brand-name">{appMeta?.name ?? '智能体'}</h1>
            </div>
            {appMeta?.description?.trim() ? (
              <p className="wf-nav-brand-desc">{appMeta.description}</p>
            ) : null}
          </div>
          <nav className="wf-nav-menu" aria-label="页面">
            <button
              type="button"
              className={`wf-nav-item ${activeNav === 'orchestration' ? 'wf-nav-item--active' : ''}`}
              aria-current={activeNav === 'orchestration' ? 'page' : undefined}
              onClick={() => handleNavChange('orchestration')}
            >
              编排
            </button>
            <button
              type="button"
              className={`wf-nav-item ${activeNav === 'settings' ? 'wf-nav-item--active' : ''}`}
              aria-current={activeNav === 'settings' ? 'page' : undefined}
              onClick={() => handleNavChange('settings')}
            >
              设置
            </button>
          </nav>
        </aside>

        <div className="wf-main">
          {activeNav === 'orchestration' ? (
            <div className="wf-orchestration">
          <div className="wf-toolbar wf-toolbar--actions-only">
            <div className="wf-toolbar-actions">
              {workspaceId && appId ? (
                <>
                  <MemoryManagement workspaceId={workspaceId} appId={appId} />
                  <span className="wf-toolbar-vsep" role="separator" aria-orientation="vertical" />
                </>
              ) : null}
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={() => setShowRunPanel(!showRunPanel)}
              >
                {showRunPanel ? '收起运行' : '运行面板'}
              </button>
              <button
                type="button"
                className="btn btn-secondary btn-sm wf-toolbar-save"
                onClick={() => void handleSave()}
                disabled={runBusy || publishing}
              >
                {saving ? (
                  '保存中…'
                ) : (
                  <>
                    <svg
                      className="wf-toolbar-save-icon"
                      width="14"
                      height="14"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      strokeWidth="2"
                      strokeLinecap="round"
                      strokeLinejoin="round"
                      aria-hidden
                    >
                      <path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z" />
                      <polyline points="17 21 17 13 7 13 7 21" />
                      <polyline points="7 3 7 8 15 8" />
                    </svg>
                    保存
                  </>
                )}
              </button>
              <button
                type="button"
                className="btn btn-primary btn-sm"
                onClick={running ? handleStopRun : handleRun}
                disabled={saving || attachments.uploading || publishing || (running && (!currentRunId || stopping)) || (!running && showRunPanel && (attachments.blocked || attachmentMismatch))}
              >
                {attachments.uploading ? '准备附件中…' : running ? (stopping ? '结束中…' : '■ 结束运行') : '▶ 运行'}
              </button>
              {workspaceId && appId && (
                <PublishMenu
                  workspaceId={workspaceId}
                  appId={appId}
                  disabled={runBusy}
                  responseSettings={startNode}
                  dirty={graph !== savedGraph.current}
                  publishing={publishing}
                  onPublish={handlePublish}
                />
              )}
            </div>
          </div>

          <div className="wf-body">
        <div className="wf-body-main">
        {/* 左侧浮动功能坞：添加节点 */}
        <div className="wf-dock" ref={dockRef}>
          <button
            type="button"
            className="wf-dock-btn"
            title="添加节点"
            onClick={() => setShowNodeDock((v) => !v)}
          >
            <svg width="20" height="20" viewBox="0 0 20 20" fill="none">
              <path d="M10 4v12M4 10h12" stroke="currentColor" strokeWidth="2" strokeLinecap="round" />
            </svg>
            <span>添加节点</span>
          </button>
          {running && (
            <button
              type="button"
              className="wf-dock-btn wf-follow-run"
              aria-pressed={followRun}
              title={followRun ? '暂停跟随当前节点' : '定位当前节点并继续跟随'}
              onClick={() => setFollowRun((value) => !value)}
            >
              <LocateFixed size={16} aria-hidden />
              {followRun ? '跟随中' : '继续跟随'}
              {latest && <span className="wf-follow-name" aria-live="polite">{latest.title}</span>}
            </button>
          )}

          {showNodeDock && (
            <>
              <div className="wf-dock-backdrop" onClick={() => setShowNodeDock(false)} />
              <div className="wf-dock-panel">
                <div className="wf-dock-panel-header">
                  <span>选择节点类型</span>
                  <button type="button" className="wf-dock-panel-close" onClick={() => setShowNodeDock(false)}>×</button>
                </div>
                <div className="wf-node-list">
                  {nodeObjects.filter((no) => no.slug !== 'start').map((no) => {
                    const iconSrc = workflowNodeIconSrc(no)
                    return (
                      <button
                        key={no.slug}
                        type="button"
                        className="wf-node-template"
                        onClick={() => handleAddNode(no)}
                      >
                        <div className="wf-node-template-icon">
                          {iconSrc ? (
                            <img src={iconSrc} alt={no.name} width={24} height={24} />
                          ) : (
                            <span className="wf-node-template-icon-placeholder">
                              {no.name.charAt(0).toUpperCase()}
                            </span>
                          )}
                        </div>
                        <div className="wf-node-template-info">
                          <div className="wf-node-template-name">{no.name}</div>
                          <div className="wf-node-template-desc">{no.description}</div>
                        </div>
                      </button>
                    )
                  })}
                  {nodeObjects.length === 0 && (
                    <p className="text-muted" style={{ padding: '0.75rem' }}>暂无可用节点</p>
                  )}
                </div>
              </div>
            </>
          )}
        </div>

        {/* 画布 */}
        <div
          className="wf-canvas"
          ref={canvasRef}
          onMouseDown={handleCanvasMouseDown}
          style={{ cursor: cursorStyle }}
        >
          <div
            className={`wf-canvas-grid${followId ? ' wf-canvas-grid--following' : ''}`}
            style={{ transform: `translate(${pan.x}px, ${pan.y}px)` }}
          >
            <svg className="wf-edges-layer" overflow="visible">
              {edges.map((edge: WorkflowEdge) => {
                const from = nodePositionMap[edge.from_node_id]
                const to = nodePositionMap[edge.to_node_id]
                if (!from || !to) return null
                const fromH = nodeHeightsRef.current[edge.from_node_id] ?? NODE_H
                const toH = nodeHeightsRef.current[edge.to_node_id] ?? NODE_H
                const { d, label } = edgePath(from, to, fromH, toH)
                const intent = intentLabels.get(`${edge.from_node_id}:${edge.to_node_id}`)
                const traversed = progress.traversed.get(edge)
                const status = traversed === 'failed' && !activeFailures.has(edge.to_node_id) ? undefined : traversed
                return (
                  <g key={`${edge.from_node_id}-${edge.to_node_id}`} data-progress={status}>
                    <path d={d} className="wf-edge-path" />
                    {status === 'running' && <path d={d} className="wf-edge-flow" />}
                    {label && intent && (
                      <text x={label.x} y={label.y} textAnchor="middle" fontSize={12} fill="var(--color-text-secondary)">
                        {intent.length > 16 ? `${intent.slice(0, 15)}…` : intent}
                      </text>
                    )}
                    <path
                      d={d}
                      className="wf-edge-hit"
                      onClick={(ev) => {
                        ev.stopPropagation()
                        removeEdge(edge.from_node_id, edge.to_node_id)
                      }}
                    />
                  </g>
                )
              })}
              {connecting && (
                <path
                  d={connectPreviewPath(
                    { x: connecting.startX, y: connecting.startY },
                    { x: connecting.mouseX, y: connecting.mouseY },
                  )}
                  className="wf-edge-preview"
                />
              )}
            </svg>

            {nodes.map((node) => {
              const pos = nodePositionMap[node.id]
              const failure = activeFailures.get(node.id)
              const event = progress.nodes.get(node.id)
              const isSelected = selectedNodeId === node.id
              const iconSrc = workflowNodeIconSrc(node)
              const cardPortList =
                node.slug === 'start' && !(node.outputs?.data?.length)
                  ? (node.inputs?.data ?? [])
                  : node.slug === 'output_message'
                    ? (node.inputs?.data ?? [])
                    : attachmentReaderOutputs(node)
              return (
                <div
                  key={node.id}
                  ref={getNodeRef(node.id)}
                  data-node-id={node.id}
                  data-progress={event?.incomplete ? undefined : event?.status}
                  className={`wf-node wf-node--${node.slug}${isSelected ? ' wf-node--selected' : ''}${failure ? ' wf-node--failed' : ''}`}
                  style={{ left: pos.x, top: pos.y, width: NODE_W, minHeight: NODE_H }}
                  onContextMenu={(ev) => handleNodeContextMenu(ev, node.id)}
                >
                  {node.slug !== 'start' && (
                    <div className="wf-port wf-port-in" data-port-in={node.id}>
                      <svg width={PORT_R * 2 + 4} height={PORT_R * 2 + 4}>
                        <circle cx={PORT_R + 2} cy={PORT_R + 2} r={PORT_R} className="wf-port-circle wf-port-circle--in" />
                      </svg>
                    </div>
                  )}
                  <div className="wf-node-header">
                    {iconSrc ? (
                      <img src={iconSrc} alt={node.name} className="wf-node-icon" width={20} height={20} />
                    ) : (
                      <span className="wf-node-icon-placeholder">{node.name.charAt(0).toUpperCase()}</span>
                    )}
                    <span className="wf-node-name" title={node.name}>{node.name}</span>
                    {event && <NodeProgress event={event} />}
                    {node.slug !== 'start' && node.slug !== 'end' && (
                      <button
                        type="button"
                        className="wf-node-delete"
                        title="删除节点"
                        onClick={(ev) => {
                          ev.stopPropagation()
                          handleDeleteNode(node.id)
                        }}
                      >
                        ×
                      </button>
                    )}
                  </div>
                  {failure ? (
                    <button
                      type="button"
                      className="wf-node-failure"
                      title={failure.message}
                      aria-label={`定位${node.name}的错误，${failure.message}`}
                      onMouseDown={(event) => event.stopPropagation()}
                      onClick={() => locateFailure(node.id)}
                    >
                      <CircleAlert size={14} aria-hidden />
                      <span>{failure.startInput ? failure.message.replace('，', '\n') : failure.message}</span>
                      <ChevronRight size={14} aria-hidden />
                    </button>
                  ) : node.description && <div className="wf-node-desc">{node.description}</div>}
                  {node.slug === 'file_read' && <div className="wf-node-desc" title={attachmentCaption(graph, node.attachment_source)}>
                    来源 · {attachmentCaption(graph, node.attachment_source)}
                  </div>}
                  {node.slug === 'file_read' && fileReaderIncludes(node, 'files') && fileReaderMode(node) === 'list' &&
                    <div className="wf-node-desc">引用 text 时提取正文，每个文件一项。</div>}
                  {cardPortList.length > 0 && (
                    <div className="wf-node-ports">
                      {cardPortList.map((o) => {
                        const source = node.slug === 'start' && startFailures.get(o.name)
                        return source ? (
                          <button
                            type="button"
                            key={o.name}
                            className="wf-node-port wf-node-port--invalid"
                            onMouseDown={(event) => event.stopPropagation()}
                            onClick={() => locateFailure(source.node.id)}
                          >
                            {o.name} 为空
                          </button>
                        ) : (
                          <span key={o.name} className="wf-node-port">
                            {o.name}: {workflowOutputType(node, o)}
                          </span>
                        )
                      })}
                    </div>
                  )}
                  <div className="wf-port wf-port-out" data-port-out={node.id}>
                    <svg width={PORT_R * 2 + 4} height={PORT_R * 2 + 4}>
                      <circle cx={PORT_R + 2} cy={PORT_R + 2} r={PORT_R} className="wf-port-circle wf-port-circle--out" />
                    </svg>
                  </div>
                </div>
              )
            })}
          </div>

          <svg className="wf-grid-bg" width="100%" height="100%">
            <defs>
              <pattern id="wf-dot-grid" width={GRID_SIZE} height={GRID_SIZE} patternUnits="userSpaceOnUse">
                <circle cx={GRID_SIZE / 2} cy={GRID_SIZE / 2} r="0.8" fill="var(--color-text-muted)" opacity="0.2" />
              </pattern>
            </defs>
            <rect width="100%" height="100%" fill="url(#wf-dot-grid)" />
          </svg>

          {contextMenu && (() => {
            const cmNode = graph?.nodes.find((n) => n.id === contextMenu.nodeId)
            const canvasRect = canvasRef.current?.getBoundingClientRect()
            if (!cmNode || !canvasRect || !canDeleteNode(contextMenu.nodeId)) return null
            return (
              <div
                className="wf-context-menu"
                style={{
                  left: contextMenu.x - canvasRect.left,
                  top: contextMenu.y - canvasRect.top,
                }}
              >
                <button
                  type="button"
                  className="wf-context-menu-item wf-context-menu-item--danger"
                  onClick={() => {
                    handleDeleteNode(contextMenu.nodeId)
                    setContextMenu(null)
                  }}
                >
                  <span className="wf-context-menu-icon" aria-hidden>
                    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                      <path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6m3 0V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2" />
                      <line x1="10" y1="11" x2="10" y2="17" />
                      <line x1="14" y1="11" x2="14" y2="17" />
                    </svg>
                  </span>
                  删除节点
                </button>
              </div>
            )
          })()}
        </div>

        {/* 右侧面板：节点编辑 */}
        {selectedNode && (
          <NodeEditorPanel
            node={selectedNode}
            imageNotice={attachmentAccess.notice}
            failure={activeFailures.get(selectedNode.id)}
            locating={reveal?.id === selectedNode.id}
            nodeObjects={nodeObjects}
            providers={providers}
            workspaceId={workspaceId ?? ''}
            graph={graph!}
            onUpdate={updateSelectedNode}
            onAddAttachmentInput={() => setGraph(current => current && addAttachmentInput(current, selectedNode.id))}
            onProvidersUpdated={setProviders}
            onClose={() => setSelectedNodeId(null)}
          />
        )}
        </div>

        {/* 底部运行输出（类似 IDE Output） */}
        {showRunPanel && (
          <aside className={`wf-run-panel${runPanelFullscreen ? ' wf-run-panel--fullscreen' : ''}`}>
            <div className="wf-run-panel-header">
              <span className="wf-run-panel-title">运行输出</span>
              <div className="wf-run-panel-header-actions">
                <button
                  type="button"
                  className="wf-run-panel-icon-btn"
                  aria-label={runPanelFullscreen ? '退出全屏' : '全屏'}
                  title={runPanelFullscreen ? '退出全屏' : '全屏'}
                  onClick={() => setRunPanelFullscreen((v) => !v)}
                >
                  {runPanelFullscreen ? (
                    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                      <path d="M8 3v3a2 2 0 0 1-2 2H3m18 0h-3a2 2 0 0 1-2-2V3m0 18v-3a2 2 0 0 1 2-2h3M3 16h3a2 2 0 0 1 2 2v3" />
                    </svg>
                  ) : (
                    <svg width="16" height="16" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden>
                      <path d="M15 3h6v6M9 21H3v-6M21 3l-7 7M3 21l7-7" />
                    </svg>
                  )}
                </button>
                <button
                  type="button"
                  className="wf-run-panel-close"
                  aria-label="收起运行输出"
                  title="收起"
                  onClick={() => setShowRunPanel(false)}
                >
                  ×
                </button>
              </div>
            </div>
            <div className="wf-run-panel-body">
              {(startPanelOutputs.length > 0 || fileInputs.length > 0 || showConversationReset || configuredForImages || configuredForFiles || attachmentMismatch) && (
                <div className="wf-run-inputs" {...(!fileInputs.length && attachments.dropZone(runBusy || !canAttach, selectFiles))}>
                  <div className="wf-run-inputs-head">
                    <div className="wf-run-inputs-title">开始节点输入</div>
                    {showConversationReset && (
                      <button
                        type="button"
                        className="btn btn-secondary btn-sm wf-run-conv-reset"
                        title="清空会话 ID，下次运行将开启新对话"
                        disabled={runBusy}
                        onClick={() => {
                          attachments.reset()
                          setStartInputs((prev) => ({ ...prev, conversation_id: '' }))
                          if (wfConvStorageKey) {
                            try {
                              localStorage.removeItem(wfConvStorageKey)
                            } catch {
                              /* ignore */
                            }
                          }
                        }}
                      >
                        重新开始对话
                      </button>
                    )}
                  </div>
                  {(configuredForImages || configuredForFiles) && attachmentAccess.notice}
                  {!fileInputs.length && (canAttach || attachmentMismatch) && <ChatAttachments draft={attachments}
                    canAdd={canAttach} images={acceptsImages} files={acceptsFiles} disabled={runBusy} onFiles={selectFiles}
                    showFields={!!orphanedAttachments.length} />}
                  {fileInputs.map((field, index) => {
                    const { images, files } = fileAccess(field.name)
                    const single = field.type === 'file'
                    const onFiles = (selected: File[]) => selectFiles(selected, field.name, single)
                    return (
                      <div className="form-group" key={field.name} role="group"
                        aria-label={field.name} {...attachments.dropZone(runBusy || !(images || files), onFiles)}>
                        <label>{field.name} <span className="text-muted">({single ? '单文件' : '文件列表'})</span></label>
                        <ChatAttachments draft={attachments} canAdd={images || files} images={images} files={files}
                          disabled={runBusy} onFiles={onFiles} single={single}
                          rows={attachments.rows.filter(row => !row.orphaned && row.field === field.name)} showStatus={index === 0} />
                        {!images && !files && attachmentAccess.enabled &&
                          <small className="ci-hint">此参数暂不可上传，请检查文件读取节点和工作空间设置。</small>}
                      </div>
                    )
                  })}
                  {fileInputs.length > 0 && orphanedAttachments.length > 0 && <ChatAttachments draft={attachments}
                    disabled={runBusy} rows={orphanedAttachments} previewOnly showFields showStatus={false} />}
                  {attachmentMismatch && <div className="wf-run-input-error" role="alert">请移除不符合当前参数配置的附件。</div>}
                  {startPanelOutputs.map((o, i) => {
                    const failure = startFailures.get(o.name)
                    return (
                      <div key={o.name} className="form-group">
                        <label htmlFor={`wf-start-${i}`}>
                          {o.name} <span className="text-muted">({o.type})</span>
                        </label>
                        <input
                          id={`wf-start-${i}`}
                          ref={(el) => {
                            if (el) startInputRefs.current.set(o.name, el)
                            else startInputRefs.current.delete(o.name)
                          }}
                          type="text"
                          disabled={runBusy}
                          aria-invalid={Boolean(failure)}
                          aria-describedby={failure ? `wf-input-error-${i}` : undefined}
                          value={startInputs[o.name] ?? ''}
                          onChange={(e) => setStartInputs((prev) => ({ ...prev, [o.name]: e.target.value }))}
                          placeholder={`输入 ${o.name}`}
                        />
                        {failure && (
                          <div id={`wf-input-error-${i}`} className="wf-run-input-error">
                            请填写 {o.name}，供「{failure.node.name}」使用
                          </div>
                        )}
                      </div>
                    )
                  })}
                </div>
              )}
              <div className="wf-run-logs">
              <div className="wf-run-logs-title">运行日志</div>
              <div className="wf-run-logs-body" ref={logsBodyRef}>
                {runNodeEvents.length === 0 && !runStreamText && runErrors.length === 0 && !runFinished ? (
                  <p className="text-muted">点击"运行"按钮开始执行工作流</p>
                ) : (
                  <>
                    {runNodeEvents.map((nd) => {
                      const failure = runFailures.get(nd.node_id)
                      return <div key={nd.node_id} className={`wf-run-node-card wf-run-node-card--${nd.status}`}>
                        <div
                          className="wf-run-node-header"
                          onClick={() => setExpandedNodes((prev) => {
                            const next = new Set(prev)
                            if (next.has(nd.node_id)) next.delete(nd.node_id)
                            else next.add(nd.node_id)
                            return next
                          })}
                        >
                          <span className={`wf-run-node-status wf-run-node-status--${nd.status}`}>
                            {nd.status === 'running' ? (
                              <svg className="wf-run-spin" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round">
                                <path d="M21 12a9 9 0 1 1-6.219-8.56" />
                              </svg>
                            ) : nd.status === 'succeeded' ? (
                              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                                <polyline points="20 6 9 17 4 12" />
                              </svg>
                            ) : nd.status === 'canceled' ? (
                              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                                <rect x="6" y="6" width="12" height="12" rx="1.5" />
                              </svg>
                            ) : (
                              <svg width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                                <line x1="18" y1="6" x2="6" y2="18" />
                                <line x1="6" y1="6" x2="18" y2="18" />
                              </svg>
                            )}
                          </span>
                          <span className="wf-run-node-title">{nd.title}</span>
                          <span className="wf-run-node-type">{nd.node_type}</span>
                          {nd.elapsed_time != null && (
                            <span className="wf-run-node-time">{nd.elapsed_time.toFixed(2)}s</span>
                          )}
                          <span className={`wf-run-node-chevron ${expandedNodes.has(nd.node_id) ? 'wf-run-node-chevron--open' : ''}`}>
                            <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                              <polyline points="9 18 15 12 9 6" />
                            </svg>
                          </span>
                        </div>
                        {failure && (
                          <div className="wf-run-failure" role="alert">
                            <span>{failure.message}</span>
                            {nodes.some((n) => n.id === nd.node_id) && (
                              <button type="button" onClick={() => locateFailure(nd.node_id)}>
                                <LocateFixed size={14} aria-hidden />定位节点
                              </button>
                            )}
                          </div>
                        )}
                        {expandedNodes.has(nd.node_id) && nd.status !== 'running' && (
                          <div className="wf-run-node-body">
                            {nd.error && nd.error !== failure?.message && <div className="wf-run-node-error">{nd.error}</div>}
                            {nd.outputs && Object.keys(nd.outputs).length > 0 && (
                              <pre className="wf-run-node-outputs">
                                {JSON.stringify(nd.outputs, (_k, v) =>
                                  typeof v === 'string' ? v.replace(/<think>[\s\S]*?<\/think>\s*/g, '').trim() : v, 2)}
                              </pre>
                            )}
                          </div>
                        )}
                      </div>
                    })}
                    {runFinished && runFields && (
                      <div className="wf-run-stream">
                        <div className="wf-run-stream-label">返回字段</div>
                        <pre className="wf-run-node-outputs">{JSON.stringify(runFields, null, 2)}</pre>
                      </div>
                    )}
                    {(streamParsed.thinking || streamParsed.content) && (
                      <div className="wf-run-stream">
                        <div className="wf-run-stream-label">模型输出</div>
                        {streamParsed.thinking && (
                          <div className="wf-run-think">
                            <div
                              className="wf-run-think-header"
                              onClick={() => setThinkExpanded((v) => !v)}
                            >
                              <svg className="wf-run-think-icon" width="14" height="14" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
                                <path d="M12 2a7 7 0 0 1 7 7c0 2.38-1.19 4.47-3 5.74V17a1 1 0 0 1-1 1H9a1 1 0 0 1-1-1v-2.26C6.19 13.47 5 11.38 5 9a7 7 0 0 1 7-7z" />
                                <line x1="9" y1="21" x2="15" y2="21" />
                              </svg>
                              <span className="wf-run-think-title">
                                {running && streamParsed.isThinking ? '思考中…' : '思考过程'}
                              </span>
                              {running && streamParsed.isThinking && <span className="wf-run-think-dot" />}
                              <span className={`wf-run-node-chevron ${thinkExpanded ? 'wf-run-node-chevron--open' : ''}`}>
                                <svg width="10" height="10" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2.5" strokeLinecap="round" strokeLinejoin="round">
                                  <polyline points="9 18 15 12 9 6" />
                                </svg>
                              </span>
                            </div>
                            {thinkExpanded && (
                              <div className="wf-run-think-body">{streamParsed.thinking}</div>
                            )}
                          </div>
                        )}
                        {streamParsed.content && (
                          <div className="wf-run-stream-content">
                            <ReactMarkdown
                              remarkPlugins={[remarkGfm]}
                              components={{
                                img: (props) => {
                                  const { src, alt } = props
                                  if (!src) return null
                                  if (isVideoUrl(src)) {
                                    return <video className="wf-run-media" src={src} controls preload="metadata" />
                                  }
                                  return <img className="wf-run-media" src={src} alt={alt || 'image'} loading="lazy" />
                                },
                              }}
                            >
                              {streamParsed.content}
                            </ReactMarkdown>
                          </div>
                        )}
                      </div>
                    )}
                    {runErrors.map((err, i) => (
                      <div key={i} className="wf-run-error-msg" role="alert">{err}</div>
                    ))}
                    {runFinished && <div className="wf-run-finished">运行结束</div>}
                  </>
                )}
              </div>
            </div>
            </div>
          </aside>
        )}
          </div>
            </div>
          ) : (
            <div className="wf-settings">
              <div className="wf-settings-card">
                <h2 className="wf-settings-title">应用设置</h2>
                <div className="form-group">
                  <label htmlFor="wf-settings-app-name">名称</label>
                  <input
                    id="wf-settings-app-name"
                    type="text"
                    value={editAppName}
                    onChange={(e) => setEditAppName(e.target.value)}
                    maxLength={APP_NAME_MAX_LEN}
                    disabled={savingAppEdit}
                  />
                  <div
                    className={`wf-settings-counter ${editAppName.trim().length >= APP_NAME_MAX_LEN ? 'wf-settings-counter--limit' : ''}`}
                  >
                    {editAppName.trim().length}/{APP_NAME_MAX_LEN}
                  </div>
                </div>
                <div className="form-group">
                  <label htmlFor="wf-settings-app-desc">描述</label>
                  <textarea
                    id="wf-settings-app-desc"
                    rows={4}
                    value={editAppDescription}
                    onChange={(e) => setEditAppDescription(e.target.value)}
                    maxLength={APP_DESC_MAX_LEN}
                    disabled={savingAppEdit}
                  />
                  <div
                    className={`wf-settings-counter ${editAppDescription.trim().length >= APP_DESC_MAX_LEN ? 'wf-settings-counter--limit' : ''}`}
                  >
                    {editAppDescription.trim().length}/{APP_DESC_MAX_LEN}
                  </div>
                </div>
                {editAppError ? <div className="error-msg">{editAppError}</div> : null}
                <div className="wf-settings-actions">
                  <button
                    type="button"
                    className="btn btn-secondary"
                    disabled={savingAppEdit}
                    onClick={() => {
                      setEditAppName(appMeta?.name ?? '')
                      setEditAppDescription(appMeta?.description ?? '')
                      setEditAppError('')
                    }}
                  >
                    重置
                  </button>
                  <button
                    type="button"
                    className="btn btn-primary"
                    disabled={savingAppEdit}
                    onClick={() => void handleSaveAppMeta()}
                  >
                    {savingAppEdit ? '保存中…' : '保存'}
                  </button>
                </div>
              </div>

              <div className="wf-settings-card" style={{ marginTop: '1rem' }}>
                <h2 className="wf-settings-title">删除智能体</h2>
                <p className="text-muted" style={{ marginBottom: '0.75rem', lineHeight: 1.5 }}>
                  删除后将移除该智能体及其工作流配置，并一并清除已发布应用、广场与编排侧相关会话及消息，且不可恢复。
                </p>
                {deleteAppError ? <div className="error-msg" style={{ marginBottom: '0.75rem' }}>{deleteAppError}</div> : null}
                <div className="wf-settings-actions">
                  <button
                    type="button"
                    className="btn btn-danger"
                    disabled={deletingApp || savingAppEdit}
                    onClick={() => {
                      setDeleteAppError('')
                      setConfirmDeleteApp(true)
                    }}
                  >
                    删除智能体
                  </button>
                </div>
              </div>
            </div>
          )}
        </div>
      </div>

      <ConfirmDialog
        open={confirmDeleteApp}
        title="确认删除智能体？"
        description={
          (appMeta?.name ?? editAppName).trim()
            ? `将永久删除「${(appMeta?.name ?? editAppName).trim()}」及其工作流、已发布版本、相关会话与消息，此操作不可恢复。`
            : '将永久删除该智能体及其工作流、已发布版本、相关会话与消息，此操作不可恢复。'
        }
        confirmText="删除"
        cancelText="取消"
        variant="danger"
        loading={deletingApp}
        onCancel={() => !deletingApp && setConfirmDeleteApp(false)}
        onConfirm={() => void confirmDeleteAppAction()}
      />
    </div>
  )
}
