import {
  ArrowLeft, BookOpen, Brain, Braces, Brackets, Check, ChevronRight, CircleAlert, CircleCheck, Code2, Cpu,
  FileSearch, FileText, Files, GitFork, Hash, Image as ImageIcon, ListTree, LoaderCircle, LocateFixed, Maximize2,
  MessageSquare, Minimize2, PanelRight, Play, Plug, Radical, RotateCcw, Save, Search, Settings2,
  Sparkles, Square, SquareCheck, Terminal, Timer, Trash2, Type, Workflow, X,
} from 'lucide-react'
import WorkflowBoard from './workflow/WorkflowBoard'
import type { WorkflowSettingsPanel } from './workflow/NodeNavigator'
import NodeSettingsSection from './workflow/NodeSettingsSection'
import AttachmentSourceSelect from './workflow/AttachmentSourceSelect'
import { useEffect, useLayoutEffect, useState, useRef, useCallback, useMemo, type ReactNode } from 'react'
import { getNodeFailures, isFailureCurrent, type NodeFailure } from './workflowFailures'
import WorkflowReturnFields from './WorkflowReturnFields'
import { showToast } from '@/utils/toast'
import { workflowProgress } from './WorkflowRunProgress'
import SkillBindings from './skills/SkillBindings'
import { useParams, Link, useNavigate } from 'react-router-dom'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import {
  workflowApi,
  typedReturnFields,
  sameReturnFields,
  promptReaderReferences,
  attachmentSourceOptions,
  isFileReaderDisabled,
  imageQuerySourceOptions,
  hasImageQueryInput,
  isFileInputType,
  updateWorkflowNode,
  hasAttachmentInput,
  migrateWorkflowAttachments,
  workflowAttachmentCapabilities,
  workflowAttachmentDependencies,
  workflowAttachmentError,
  fileReaderIncludes,
  fileExtractOutputs,
  sameAttachmentNodes,
  workflowDebugInputs,
  workflowFileInputs,
  consumeWorkflowStream,
  type WorkflowRunNode,
  migrateLegacyStartNodeFields,
  type WorkflowNode,
  type WorkflowNodeInput,
  type WorkflowNodeOutput,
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
import KnowledgeBaseRetrievalParameters from '@/components/KnowledgeBaseRetrievalParameters'
import WorkspaceGroupedModelSelect from '@/components/WorkspaceGroupedModelSelect'
import MemoryManagement from '@/components/MemoryManagement'
import CodeEditor from '@/components/CodeEditor'
import ConfirmDialog from '@/components/ConfirmDialog'
import { getApiErrorMessage } from '@/api/client'
import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'
import { NodeGlyph, workflowNodeTypeLabel } from './workflow/NodeGlyph'
import { attachmentReaderOutputs, fileReaderPromptNodes, isLegacyReaderOutput, legacyReaderInputs, workflowOutputType } from './workflow/display'
import './workflow/workspace.css'
import './workflow/canvas.css'
import './workflow/inspector.css'
import './workflow/debug.css'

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
      node.operation === 'extract' || isFileReaderDisabled(node) || output.name !== 'text' || output.type !== 'array') } }
      : node.slug === 'start' ? { ...node, inputs: { data: (node.inputs?.data ?? []).filter(input => !isFileInputType(input.type)) } }
      : node)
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
  label?: string
  upstreamNodes: WorkflowNode[]
}

const VAR_REF_RE = /\{\{([^}.]+)\.([^}]+)\}\}/g

function escapeHtml(s: string): string {
  return s.replace(/&/g, '&amp;').replace(/</g, '&lt;').replace(/>/g, '&gt;').replace(/"/g, '&quot;')
}

function VarRefInput({ value, onChange, placeholder, multiline, label, rows = 3, upstreamNodes }: VarRefInputProps) {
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
      if (!multiline && e.key === 'Enter') {
        e.preventDefault()
      }
    },
    [multiline],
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
    if (n.slug !== 'file_read') {
      for (const inp of n.inputs?.data ?? []) {
        if (inp.name) params.push({ name: inp.name, source: 'input' })
      }
    }
    for (const out of n.outputs?.data ?? []) {
      if (out.name && (n.slug !== 'file_read' || !isLegacyReaderOutput(out))) {
        params.push({ name: out.name, source: 'output', type: workflowOutputType(n, out) })
      }
    }
    return params
  }
  const availableNodes = upstreamNodes.filter(node => node.slug !== 'file_read' || collectParams(node).length > 0)

  return (
    <div ref={wrapRef} className="wf-varref-wrap" onKeyDown={event => {
      if (event.key === 'Escape' && showPopup) {
        event.preventDefault()
        event.stopPropagation()
        setShowPopup(false)
        setPickedNode(null)
        editRef.current?.focus()
      }
    }}>
      <div
        ref={editRef}
        className={`wf-varref-editable ${multiline ? 'wf-varref-editable--multi' : ''}`}
        contentEditable
        suppressContentEditableWarning
        role="textbox"
        aria-label={label ?? placeholder ?? '参数值'}
        aria-multiline={!!multiline}
        style={multiline ? { minHeight: `${rows * 1.65 + 1.15}em` } : undefined}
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
              {availableNodes.length === 0 && (
                <div className="wf-varref-empty">无可用上游节点</div>
              )}
              {availableNodes.map((n) => (
                <button
                  key={n.id}
                  type="button"
                  className="wf-varref-item"
                  onClick={() => setPickedNode(n)}
                >
                  <NodeGlyph node={n} />
                  <span className="wf-varref-item-name">{n.name}</span>
                  <span className="wf-varref-item-slug">{workflowNodeTypeLabel(n.slug)}</span>
                </button>
              ))}
            </>
          ) : (
            <>
              <div className="wf-varref-popup-title">
                <button
                  type="button"
                  className="wf-varref-back"
                  aria-label="返回选择节点"
                  onClick={() => setPickedNode(null)}
                >
                  <ArrowLeft size={15} aria-hidden />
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
  const triggerRef = useRef<HTMLButtonElement>(null)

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
    <div className="wf-model-params-popover-wrap" ref={wrapRef} onKeyDown={event => {
      if (event.key === 'Escape' && open) {
        event.stopPropagation()
        setOpen(false)
        triggerRef.current?.focus()
      }
    }}>
      <button
        ref={triggerRef}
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
  onProvidersUpdated: (list: Provider[]) => void
  onClose: () => void
}) {
  const slug = node.slug
  const fieldProps = (field: string) => failure?.field === field
    ? { 'data-wf-invalid': true }
    : {}
  function issueProps(...fields: string[]) {
    const field = failure?.field
    return {
      issue: field && fields.some(key => field === key || field.startsWith(key + '.')) ? failure : undefined,
      locating,
    }
  }

  const template = nodeObjects.find((t) => t.slug === slug)
  const nodeTypeLabel = workflowNodeTypeLabel(slug, template?.name)
  const builtInInputNames = new Set(slug === 'start' ? ['text', 'conversation_id'] : (template?.inputs?.data ?? []).map((p) => p.name))
  const builtInOutputNames = new Set((template?.outputs?.data ?? []).map((p) => p.name))

  const upstreamNodes = getUpstreamNodes(graph, node.id)
  const readerReferences = node.slug === 'llm' ? promptReaderReferences(node.user_prompt)
    .filter(ref => graph.nodes.some(source => source.id === ref.id && (source.slug === 'file_read' ||
      ref.field === 'images' && source.slug === 'knowledge_base' && source.dataset_type === 'image'))) : []
  const promptUsesImages = readerReferences.some(ref => ref.field === 'images')
  const userPromptReaders = node.slug === 'llm' ? fileReaderPromptNodes(graph, node.id) : []
  const userPromptNodes = new Map(upstreamNodes.map(source => [source.id, source]))
  for (const reader of userPromptReaders) userPromptNodes.set(reader.id, reader)

  const directDownstreamNodes = getDirectDownstreamNodes(graph, node.id)

  const [datasets, setDatasets] = useState<Dataset[]>([])
  const [dsPage, setDsPage] = useState(1)
  const [dsTotalPage, setDsTotalPage] = useState(1)
  const [dsLoading, setDsLoading] = useState(false)
  const datasetSelection = useRef(0)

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
              dataset_type: ds.dataset_type,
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
  const isOutputMessageNode = slug === 'output_message'
  const includesImages = isFileReadNode && fileReaderIncludes(node, 'images')
  const includesFiles = isFileReadNode && fileReaderIncludes(node, 'files')
  const legacyReader = isFileReadNode && node.operation !== 'extract'
  const updateReaderKinds = (include_images: boolean, include_files: boolean) => {
    const patch = { include_images, include_files }
    onUpdate(legacyReader ? patch : { ...patch, outputs: { data: fileExtractOutputs({ ...node, ...patch }) } })
  }
  const readerSources = isFileReadNode ? attachmentSourceOptions(graph, node.id) : []
  const selectedSource = readerSources.find(source => source.node.id === node.attachment_source?.node_id)
  const validReaderSource = isFileReadNode && hasAttachmentInput(graph, node)
  const outputs = attachmentReaderOutputs(node)
  const isIntentRecognitionNode = slug === 'intent_recognition'
  const isKnowledgeBaseNode = slug === 'knowledge_base'
  const isImageSearchNode = isKnowledgeBaseNode && node.dataset_type === 'image'
  const queryByImage = isImageSearchNode && node.image_query_mode === 'image'
  const imageSources = queryByImage ? imageQuerySourceOptions(graph, node.id) : []
  const validImageSource = queryByImage && hasImageQueryInput(graph, node)
  const imageRetrieval = (node.retrieval_method ?? {}) as {
    top_k?: number; score_threshold_enable?: boolean; score_threshold?: number
  }
  const isMemoryWriteNode = slug === 'memory_write'
  const isMemoryReadNode = slug === 'memory_read'
  const hasRetrievalSettings = isKnowledgeBaseNode || isMemoryReadNode

  const [kbProviderKey, setKbProviderKey] = useState(0)
  const [kbEmbedMeta, setKbEmbedMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})
  const [kbRerankGroups, setKbRerankGroups] = useState<GroupedSelectGroup[]>([])
  const [kbRerankMeta, setKbRerankMeta] = useState<Record<string, { providerId: string; modelName: string }>>({})

  useEffect(() => {
    if (!hasRetrievalSettings || !workspaceId) return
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
  }, [workspaceId, hasRetrievalSettings, kbProviderKey])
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
  const inputs = node.inputs?.data ?? []
  const messageInputIndex = isOutputMessageNode ? inputs.findIndex(input => input.name === 'output') : -1
  const messageValue = inputs[messageInputIndex]?.value
  const compatibleInputs = isFileReadNode ? legacyReaderInputs(node) : undefined
  const inputCount = compatibleInputs?.length ?? (
    inputs.filter((input, index) => index !== messageInputIndex && !(queryByImage && input.name === 'query')).length +
    Number(queryByImage)
  )
  const primaryOutputs = isFileReadNode ? outputs.filter(output => !isLegacyReaderOutput(output)) : outputs
  const hasDedicatedConfig = ['llm', 'intent_recognition', 'code', 'file_read', 'knowledge_base', 'memory_read', 'memory_write'].includes(slug)
  const fieldsSummary = (count: number) => count ? count + ' 个' : '未配置'
  const disconnectedIntent = intentMatching.some(item => item.node_id && !directDownstreamNodes.some(n => n.id === item.node_id))

  return (
    <aside className="wf-editor-panel" aria-label="节点配置">
      <header className="wf-editor-header">
        <NodeGlyph node={node} />
        <div className="wf-editor-heading">
          <h2 title={node.name || nodeTypeLabel}>{node.name || nodeTypeLabel}</h2>
          {node.name && node.name !== nodeTypeLabel && <p>{nodeTypeLabel}</p>}
        </div>
        <button type="button" className="wf-editor-close" aria-label="关闭节点配置" title="关闭节点配置" onClick={onClose}>
          <X size={17} aria-hidden />
        </button>
      </header>
      {failure && (
        <div className="wf-editor-error" role="status">
          <CircleAlert size={15} aria-hidden />
          <span>{failure.message}</span>
        </div>
      )}
      <div className="wf-editor-scroll">
        <NodeSettingsSection title="基本信息" icon={Settings2} alwaysOpen>
          <div className="form-group">
            <label htmlFor="wf-node-name">节点名称</label>
            <input id="wf-node-name" type="text" value={node.name} onChange={(e) => setField('name', e.target.value)} />
          </div>
          <div className="form-group">
            <label htmlFor="wf-node-description">描述 <span className="wf-editor-optional">可选</span></label>
            <textarea
              id="wf-node-description"
              rows={2}
              value={node.description}
              onChange={(e) => setField('description', e.target.value)}
            />
          </div>
        </NodeSettingsSection>

        {(slug === 'llm' || slug === 'intent_recognition') && (
          <NodeSettingsSection title="模型配置" icon={Cpu} alwaysOpen
            {...issueProps('provider_config', 'model_params')} invalidBody={failure?.field === 'provider_config'}>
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
          </NodeSettingsSection>
        )}

        {/* LLM: 提示词 */}
        {slug === 'llm' && (
          <NodeSettingsSection title="提示词" icon={FileText} alwaysOpen {...issueProps('system_prompt', 'user_prompt')}>
            <div className="form-group" {...fieldProps('system_prompt')}>
              <label>系统提示词</label>
              <VarRefInput
                multiline
                label="系统提示词"
                rows={3}
                value={((node as Record<string, unknown>).system_prompt as string) ?? ''}
                placeholder="输入系统提示词，输入 @ 引用变量"
                upstreamNodes={upstreamNodes}
                onChange={(val) => setField('system_prompt', val)}
              />
            </div>
            <div className="form-group" {...fieldProps('user_prompt')}>
              <label>用户提示词</label>
              <VarRefInput
                multiline
                label="用户提示词"
                rows={3}
                value={((node as Record<string, unknown>).user_prompt as string) ?? ''}
                placeholder="输入用户提示词，输入 @ 引用变量"
                upstreamNodes={[...userPromptNodes.values()]}
                onChange={(val) => setField('user_prompt', val)}
              />
              {userPromptReaders.length > 0 && !readerReferences.length &&
                <small className="ci-hint">输入 @ 可引用文件读取节点的 text。</small>}
              {promptUsesImages &&
                !providers.find(p => p.id === providerConfig?.provider_id)?.models?.find(m =>
                  m.id === providerConfig?.model_id)?.supports_vision &&
                <span role="alert">调试或发布前，请选择支持图片输入的模型。</span>}
              {imageNotice}
            </div>
          </NodeSettingsSection>
        )}

        {slug === 'llm' && (
          <NodeSettingsSection title="技能" icon={Sparkles} summary={fieldsSummary(node.skill_bindings?.length ?? 0)}
            {...issueProps('skill_bindings')} invalidBody={failure?.field === 'skill_bindings'}>
            <SkillBindings
              key={`${workspaceId}:${node.id}`}
              workspaceId={workspaceId}
              bindings={node.skill_bindings ?? []}
              onChange={(skill_bindings) => onUpdate({ skill_bindings })}
              alwaysOnly
            />
          </NodeSettingsSection>
        )}

        {isIntentRecognitionNode && (
          <NodeSettingsSection title="提示词" icon={FileText} alwaysOpen {...issueProps('system_prompt')}>
            <div className="form-group" {...fieldProps('system_prompt')}>
              <label htmlFor="wf-intent-system-prompt">系统提示词</label>
              <textarea
                id="wf-intent-system-prompt"
                rows={3}
                value={((node as Record<string, unknown>).system_prompt as string) ?? ''}
                onChange={(e) => setField('system_prompt', e.target.value)}
              />
            </div>
          </NodeSettingsSection>
        )}

        {/* Code: 代码配置 */}
        {isCodeNode && <>
          <NodeSettingsSection title="代码配置" icon={Code2} alwaysOpen {...issueProps('language', 'code')}>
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
                  <RotateCcw size={13} aria-hidden />
                  重置模板
                </button>
              </div>
              <CodeEditor
                language={currentLang}
                value={currentCode}
                onChange={(val) => setField('code', val)}
              />
            </div>
          </NodeSettingsSection>
          <NodeSettingsSection title="执行设置" icon={Timer}
            summary={((node as Record<string, unknown>).timeout_seconds ?? 30) + ' 秒'}
            {...issueProps('timeout_seconds')}>
            <div className="form-group" {...fieldProps('timeout_seconds')}>
              <label htmlFor="wf-code-timeout">超时（秒）</label>
              <input
                id="wf-code-timeout"
                type="number"
                min={1}
                max={300}
                value={((node as Record<string, unknown>).timeout_seconds as number) ?? 30}
                onChange={(e) => setField('timeout_seconds', parseInt(e.target.value) || 30)}
              />
            </div>
          </NodeSettingsSection>
        </>}

        {isKnowledgeBaseNode && (
          <NodeSettingsSection title="知识库配置" icon={BookOpen} alwaysOpen {...issueProps('database_id')}>
            <div className="form-group" {...fieldProps('database_id')}>
              <label htmlFor="wf-database">知识库</label>
              <Select
                id="wf-database"
                value={selectedDatabaseId}
                placeholder="请选择知识库"
                options={datasets.map(ds => ({ value: ds.id, label: ds.name,
                  hint: ds.dataset_type === 'image' ? '图片知识库' : '文档知识库' }))}
                hasMore={dsPage < dsTotalPage}
                loadingMore={dsLoading}
                onLoadMore={() => loadDatasets(dsPage + 1, true)}
                onChange={async (val) => {
                  const selection = ++datasetSelection.current
                  const nextType = datasets.find(ds => ds.id === val)?.dataset_type ?? 'document'
                  if (val && nextType === 'image') {
                    onUpdate({
                      database_id: val,
                      dataset_type: 'image',
                      image_query_mode: node.image_query_mode ?? 'text',
                      retrieval_method: isImageSearchNode ? node.retrieval_method : { top_k: 3 },
                      outputs: { data: [{ name: 'image_results', type: 'array' }, { name: 'images', type: 'array' }] },
                    })
                    return
                  }
                  const update: Partial<WorkflowNode> = {
                    database_id: val,
                    dataset_type: val ? 'document' : undefined,
                    image_query_mode: undefined,
                    image_query_source: undefined,
                    retrieval_method: undefined,
                    ...(isImageSearchNode ? { outputs: { data: [
                      { name: 'segment_results', type: 'array' }, { name: 'segment_text', type: 'string' },
                    ] } } : {}),
                  }
                  onUpdate(update)
                  if (!val || !workspaceId) return
                  try {
                    const { data } = await datasetApi.getProcessRule(workspaceId, val)
                    if (selection !== datasetSelection.current) return
                    const parsed = parseRetrievalMethodFromApi(
                      data.data?.dataset.retrieval_method, kbEmbedMeta, kbRerankMeta, DEFAULT_RETRIEVAL_METHOD,
                    )
                    onUpdate({ retrieval_method: retrievalMethodPayloadToGoShape(parsed) })
                  } catch {
                    // Leave the retrieval settings available for manual configuration.
                  }
                }}
              />
            </div>
            {isImageSearchNode && (
              <div className="form-group">
                <label htmlFor="wf-image-query-mode">查询方式</label>
                <Select id="wf-image-query-mode" value={node.image_query_mode ?? 'text'}
                  options={[{ value: 'text', label: '文字搜图' }, { value: 'image', label: '图片搜图' }]}
                  onChange={value => onUpdate({
                    image_query_mode: value === 'image' ? 'image' : 'text',
                    image_query_source: value === 'image' ? node.image_query_source : undefined,
                  })} />
              </div>
            )}
          </NodeSettingsSection>
        )}

        {isMemoryWriteNode && <>
          <NodeSettingsSection title="记忆层级" icon={Brain} alwaysOpen {...issueProps('memory_layers')}>
            <div className="form-group" {...fieldProps('memory_layers')}>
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
          </NodeSettingsSection>
          <NodeSettingsSection title="摘要模型" icon={Cpu} alwaysOpen {...issueProps('summary_model', 'summary_model_params')}>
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
          </NodeSettingsSection>
        </>}

        {hasRetrievalSettings && (
          <NodeSettingsSection title="检索设置" icon={Search} alwaysOpen={isMemoryReadNode}
            summary={isKnowledgeBaseNode && !selectedDatabaseId ? '等待选择知识库' : undefined}
            {...issueProps('retrieval_method')} invalidBody={failure?.field === 'retrieval_method'}>
            {isImageSearchNode ? (
              <div className="wf-kb-retrieval-popover wf-kb-retrieval-popover--inline"
                role="group" aria-label="知识库检索设置">
                <KnowledgeBaseRetrievalParameters
                  value={{
                    top_k: imageRetrieval.top_k ?? 3,
                    score_threshold_enabled: imageRetrieval.score_threshold_enable ?? false,
                    score_threshold: imageRetrieval.score_threshold ?? 0.5,
                  }}
                  thresholdStep={0.01}
                  onChange={patch => setField('retrieval_method', {
                    ...imageRetrieval,
                    top_k: patch.top_k ?? imageRetrieval.top_k ?? 3,
                    score_threshold_enable: patch.score_threshold_enabled ?? imageRetrieval.score_threshold_enable ?? false,
                    score_threshold: patch.score_threshold ?? imageRetrieval.score_threshold ?? 0.5,
                  })}
                />
                <p className="ci-hint">下游模型引用原图（images）时，Top K 最大为 4。</p>
              </div>
            ) : isMemoryReadNode || selectedDatabaseId ? (
              <KnowledgeBaseRetrievalSettings
                workspaceId={workspaceId}
                databaseId={selectedDatabaseId}
                requireDatabase={isKnowledgeBaseNode}
                panelMode="inline"
                nodeId={node.id}
                storedGo={(node as Record<string, unknown>).retrieval_method}
                embeddingModelMeta={kbEmbedMeta}
                rerankerGroups={kbRerankGroups}
                rerankerModelMeta={kbRerankMeta}
                onCommitRetrieval={(go) => onUpdate({ retrieval_method: go } as Partial<WorkflowNode>)}
                onReloadKbProviders={() => setKbProviderKey((k) => k + 1)}
              />
            ) : <p className="wf-editor-empty">请先选择知识库。</p>}
          </NodeSettingsSection>
        )}

        {isFileReadNode && <NodeSettingsSection title="附件读取" icon={FileSearch} alwaysOpen
          bodyClassName="wf-reader-settings"
          {...issueProps('attachment_source', 'include_files', 'include_images', 'operation')}>
          <div className="wf-attachment-field" {...fieldProps('attachment_source')}>
            <p className="wf-editor-subtitle">附件来源</p>
            <AttachmentSourceSelect source={validReaderSource ? node.attachment_source : undefined} options={readerSources}
              placeholder="请选择上游节点和文件字段" emptyMessage="暂无已连接的上游节点"
              onChange={attachment_source => onUpdate({ attachment_source })} />
            {node.attachment_source && !validReaderSource && (
              <p className="ci-hint">{selectedSource ? '原附件字段不可用，请重新选择。' : '原附件来源已断开，恢复连线后可继续使用。'}</p>
            )}
            {selectedSource?.node.slug === 'file_read' && validReaderSource && (
              <p className="ci-hint">此来源只提供文件。</p>
            )}
          </div>
          <div className="wf-reader-kinds" role="group" aria-label="附件类型"
            {...fieldProps('include_files')} {...fieldProps('include_images')}>
            <p className="wf-editor-subtitle">附件类型</p>
            <div className="wf-reader-kind-options">
              <Checkbox label={<span className="wf-reader-kind-label"><ImageIcon size={17} aria-hidden />图片</span>}
                checked={includesImages}
                onChange={include_images => updateReaderKinds(include_images, includesFiles)} />
              <Checkbox label={<span className="wf-reader-kind-label"><FileText size={17} aria-hidden />文件</span>}
                checked={includesFiles}
                onChange={include_files => updateReaderKinds(includesImages, include_files)} />
            </div>
          </div>
        </NodeSettingsSection>}

        {isOutputMessageNode && (
          <NodeSettingsSection title="消息正文" icon={MessageSquare} alwaysOpen {...issueProps('inputs.output')}>
            <div {...fieldProps('inputs.output')}>
              <VarRefInput label="消息正文" multiline rows={4}
                value={messageValue == null ? '' : String(messageValue)}
                placeholder="输入要发送的消息"
                upstreamNodes={upstreamNodes}
                onChange={value => {
                  if (messageInputIndex >= 0) updateInput(messageInputIndex, { value })
                  else onUpdate({ inputs: { data: [...inputs, { name: 'output', type: 'string', value }] } })
                }} />
              <p className="wf-message-editor-hint">输入 <kbd>@</kbd> 引用上游变量</p>
            </div>
          </NodeSettingsSection>
        )}

        {(!(isFileReadNode || isOutputMessageNode) || inputCount > 0) &&
          <NodeSettingsSection title={isFileReadNode ? '旧版筛选参数' : isOutputMessageNode ? '其他输入参数' : '输入参数'}
            icon={Brackets} alwaysOpen={queryByImage || (!hasDedicatedConfig && !isOutputMessageNode)}
            summary={fieldsSummary(inputCount)}
            {...(isOutputMessageNode ? issueProps(...inputs.flatMap((input, i) => (
              i === messageInputIndex ? [] : ['inputs.' + input.name]
            ))) : issueProps('inputs', ...(queryByImage ? ['image_query_source'] : [])))}
            add={isFileReadNode || isOutputMessageNode ? undefined : { label: '添加输入参数', run: addInput }}>
          {!inputCount && (
            <p className="text-muted wf-editor-empty">暂无输入参数</p>
          )}
          {queryByImage && (
            <div className="wf-editor-param-card" {...fieldProps('image_query_source')}>
              <div className="wf-editor-param-row">
                <input type="text" aria-label="输入参数名" value="file" readOnly className="wf-editor-readonly" />
                <span className="wf-editor-fixed-type wf-param-type">文件</span>
                <span className="wf-editor-builtin-badge" title="内置参数，不可删除">内置</span>
              </div>
              <div className="wf-editor-param-value">
                <AttachmentSourceSelect label="输入参数 file 的值"
                  source={validImageSource ? node.image_query_source : undefined}
                  options={imageSources} placeholder="请选择开始节点的单文件参数"
                  emptyMessage="请连接开始节点并添加单文件参数"
                  onChange={image_query_source => onUpdate({ image_query_source })} />
              </div>
            </div>
          )}
          {compatibleInputs?.some(input => input.name === 'ordinal') && (
            <p className="wf-editor-empty">ordinal 按上传顺序选择附件，从 1 开始。选择图片时，留空或填 0 表示读取全部图片。</p>
          )}
          {inputs.map((inp, i) => {
            if (i === messageInputIndex || queryByImage && inp.name === 'query' ||
              compatibleInputs && !compatibleInputs.includes(inp)) return null
            const isStart = slug === 'start'
            const isFile = isStart && isFileInputType(inp.type)
            const isBuiltIn = isFileReadNode || (!isFile && builtInInputNames.has(inp.name) &&
              (!isStart || node.inputs?.data.findIndex(field => field.name === inp.name) === i))
            const parameterTypes = isStart ? START_PARAM_TYPES : PARAM_TYPES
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
                  {isBuiltIn ? (
                    <span className="wf-editor-fixed-type wf-param-type">{parameterTypes.find(type => type.value === inp.type)?.label ?? inp.type}</span>
                  ) : (
                    <Select aria-label={`输入参数 ${inp.name || i + 1} 的类型`} className="wf-param-type"
                      value={inp.type} options={parameterTypes} onChange={type => updateInput(i, { type })} />
                  )}
                  {isBuiltIn ? (
                    <span className="wf-editor-builtin-badge" title="内置参数，不可删除">内置</span>
                  ) : (
                    <button type="button" className="wf-editor-remove-btn" aria-label={`移除输入参数 ${inp.name || i + 1}`} onClick={() => removeInput(i)}>
                      <X size={16} aria-hidden />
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
                        label={`输入参数 ${inp.name || i + 1} 的值`}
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
        </NodeSettingsSection>}

        {/* 意图识别：意图匹配列表（占据原「输出参数」区域） */}
        {isIntentRecognitionNode && (
          <NodeSettingsSection title="意图匹配列表" icon={GitFork} alwaysOpen
            {...issueProps('intent_matching')} invalidBody={failure?.field === 'intent_matching'}
            add={{ label: '添加意图', run: () => setField('intent_matching', [...intentMatching, { intent: '', node_id: '' }]) }}>
            {intentMatching.length === 0 && (
              <p className="text-muted wf-editor-empty">暂无匹配项，点击 + 添加</p>
            )}
            {disconnectedIntent && (
              <p className="wf-run-input-error" role="alert">目标节点已断开，请恢复连线或重新选择下游节点。</p>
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
                  placeholder={item.node_id ? '目标已断开' : '选择目标节点'}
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
                  aria-label={`移除意图 ${item.intent || i + 1}`}
                  onClick={() => setField('intent_matching', intentMatching.filter((_, j) => j !== i))}
                >
                  <X size={16} aria-hidden />
                </button>
              </div>
            ))}
          </NodeSettingsSection>
        )}

        {isOutputMessageNode && (
          <WorkflowReturnFields fields={node.return_fields ?? []} upstream={upstreamNodes}
            onChange={return_fields => onUpdate({ return_fields })} {...issueProps('return_fields')} />
        )}

        {!isStartNode && !isIntentRecognitionNode && !isOutputMessageNode && (
        <NodeSettingsSection title="输出参数" icon={Braces} summary={fieldsSummary(primaryOutputs.length)}
          {...(isFileReadNode ? issueProps('outputs.text', 'outputs.images') : issueProps('outputs'))}
          add={isCodeNode || isFileReadNode || isImageSearchNode ? undefined : { label: '添加输出参数', run: addOutput }}>
          {isCodeNode && (
            <p className="text-muted wf-editor-empty" style={{ fontSize: '0.75rem' }}>
              根据代码 return 语句自动解析字段名，请选择实际返回类型
            </p>
          )}
          {primaryOutputs.length === 0 && !isCodeNode && (
            <p className="text-muted wf-editor-empty">暂无输出参数</p>
          )}
          {primaryOutputs.map((out, i) => {
            const isBuiltIn = isFileReadNode || isImageSearchNode || builtInOutputNames.has(out.name)
            const isAutoDetected = isCodeNode
            const isReadOnly = isBuiltIn || isAutoDetected
            return (
              <div key={i} className="wf-editor-param-row wf-editor-output-row" {...fieldProps(`outputs.${out.name}`)}>
                <input
                  type="text"
                  placeholder="参数名"
                  value={out.name}
                  readOnly={isReadOnly}
                  className={isReadOnly ? 'wf-editor-readonly' : ''}
                  onChange={(e) => updateOutput(i, { name: e.target.value })}
                />
                {isBuiltIn ? (
                  <span className={`wf-editor-fixed-type wf-param-type${isFileReadNode ? ' wf-reader-type' : ''}`}>
                    {workflowOutputType(node, out)}
                  </span>
                ) : (
                  <Select aria-label={`输出参数 ${out.name || i + 1} 的类型`} className="wf-param-type"
                    value={out.type} options={PARAM_TYPES} onChange={type => updateOutput(i, { type })} />
                )}
                {isBuiltIn ? (
                  <span className="wf-editor-builtin-badge" title="内置参数，不可删除">内置</span>
                ) : isAutoDetected ? (
                  <span className="wf-editor-builtin-badge" title="从代码自动检测">自动</span>
                ) : (
                  <button type="button" className="wf-editor-remove-btn" aria-label={`移除输出参数 ${out.name || i + 1}`} onClick={() => removeOutput(i)}>
                    <X size={16} aria-hidden />
                  </button>
                )}
              </div>
            )
          })}
        </NodeSettingsSection>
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

  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)

  const [settingsPanel, setSettingsPanel] = useState<WorkflowSettingsPanel | null>(null)
  const [confirmLeave, setConfirmLeave] = useState(false)
  const [confirmStop, setConfirmStop] = useState(false)
  const [reload, setReload] = useState(0)
  const [saving, setSaving] = useState(false)
  const [saveError, setSaveError] = useState('')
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
  const [showRunPanel, toggleDebug] = useState(false)
  function setShowRunPanel(open: boolean) {
    if (open) {
      setSelectedNodeId(null)
      setSettingsPanel(null)
    }
    toggleDebug(open)
  }
  function selectNode(id: string | null) {
    if (id) setShowRunPanel(false)
    setSettingsPanel(null)
    setSelectedNodeId(id)
  }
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
  const metaDirty = !!appMeta && (editAppName !== appMeta.name || editAppDescription !== (appMeta.description ?? ''))
  useEffect(() => {
    if (appMeta) {
      setEditAppName(appMeta.name)
      setEditAppDescription(appMeta.description ?? '')
    }
  }, [appMeta])

  useEffect(() => {
    if (!showRunPanel) setRunPanelFullscreen(false)
  }, [showRunPanel])

  const logsBodyRef = useRef<HTMLDivElement>(null)
  const followLogs = useRef(true)
  const prevIsThinking = useRef(false)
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
    let ignore = false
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
        if (ignore) return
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
        if (!ignore) setError(getApiErrorMessage(err, '加载工作流失败'))
      } finally {
        if (!ignore) setLoading(false)
      }
    }
    void load()
    return () => { ignore = true }
  }, [workspaceId, appId, initStartInputs, reload])

  const streamParsed = useMemo(() => parseStreamContent(runStreamText), [runStreamText])

  useEffect(() => {
    if (prevIsThinking.current && !streamParsed.isThinking) {
      setThinkExpanded(false)
    }
    prevIsThinking.current = streamParsed.isThinking
  }, [streamParsed.isThinking])

  useEffect(() => {
    const el = logsBodyRef.current
    if (el && followLogs.current) el.scrollTop = el.scrollHeight
  }, [runNodeEvents, runStreamText, runErrors, runFinished, runFailures, showRunPanel])

  const selectedNode = graph?.nodes.find((n) => n.id === selectedNodeId) ?? null

  // 快速节点的开始与结束可能在同一次渲染中到达，仍要能看到最后经过的节点。
  const latest = progress.current ?? runNodeEvents[runNodeEvents.length - 1]
  const followId = followRun && (running || runFinished) ? latest?.node_id : undefined
  const activeFailures = new Map<string, NodeFailure>()
  const startFailures = new Map<string, NodeFailure>()
  for (const node of graph?.nodes ?? []) {
    const failure = runFailures.get(node.id)
    if (!failure || !isFailureCurrent(failure, node, startInputs)) continue
    activeFailures.set(node.id, failure)
    if (failure.startInput) startFailures.set(failure.startInput, failure)
  }

  function locateFailure(id: string) {
    setRunPanelFullscreen(false)
    setFollowRun(false)
    if (activeFailures.get(id)?.startInput) setShowRunPanel(true)
    else selectNode(id)
    setReveal({ id, explicit: true })
  }

  useLayoutEffect(() => {
    if (!reveal || runPanelFullscreen) return
    const input = runFailures.get(reveal.id)?.startInput
    if (reveal.explicit && input) startInputRefs.current.get(input)?.focus()
    setReveal(null)
  }, [reveal, runFailures, runPanelFullscreen])

  const updateAttachmentField = attachments.updateField
  const updateSelectedNode = useCallback(
    (patch: Partial<WorkflowNode>, previousFile?: string, nextFile?: string) => {
      if (!selectedNodeId) return
      if (previousFile !== undefined) updateAttachmentField(previousFile, nextFile)
      setGraph(current => current && updateWorkflowNode(current, selectedNodeId, patch, previousFile, nextFile))
    },
    [selectedNodeId, updateAttachmentField],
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
        throw new Error('API 响应方式未保存，请重新加载后重试')
      }
      savedGraph.current = graph
      setSaveError('')
      if (!beforeRun) showToast('保存成功', 'success')
      return true
    } catch (err) {
      setSaveError(getApiErrorMessage(err, '请检查网络连接后重试'))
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
    followLogs.current = true
    setFollowRun(true)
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
            (result.detail === error || result.detail === `node ${node_id} failed: ${error}` ||
              (!result.detail && result.message === error)))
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
      setConfirmStop(false)
      setStopping(false)
      setCurrentRunId('')
    }
  }

  const handleStopRun = () => setConfirmStop(true)
  const stopRun = async () => {
    setConfirmStop(false)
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
      if (data.data) {
        setAppMeta(data.data)
        showToast('应用设置已保存', 'success')
      }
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

  if (loading) return <div className="wf-state" role="status"><LoaderCircle className="wf-run-spin" size={22} />正在加载工作流…</div>
  if (error || !graph) return <div className="wf-state" role="alert">
    <CircleAlert size={23} />{error || '暂时无法读取工作流草稿'}
    <button className="btn btn-secondary" onClick={() => setReload(v => v + 1)}>重试</button>
    <Link to="/apps">返回智能体</Link>
  </div>

  const dirty = graph !== savedGraph.current
  const startNode = graph.nodes.find(n => n.slug === 'start')
  const startRunFields =
    startNode?.inputs?.data?.length
      ? startNode.inputs.data
      : startNode?.outputs?.data ?? []
  const startPanelOutputs = startRunFields.filter((o) => o.name !== 'conversation_id' && !isFileInputType(o.type))
  const showConversationReset = startRunFields.some((o) => o.name === 'conversation_id')

  const title = appMeta?.name || '未命名工作流'
  return (
    <div className="wf-page">
      <header className="wf-toolbar">
        <div className="wf-identity">
          <Link to="/apps" className="wf-icon" aria-label="返回智能体" title="返回智能体" onClick={e => {
            if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || !dirty && !metaDirty) return
            e.preventDefault()
            setConfirmLeave(true)
          }}><ArrowLeft size={19} /></Link>
          <span className="wf-mark"><Workflow size={21} /></span>
          <h1 title={title}>{title}</h1>
          <span className="wf-kind">工作流</span>
          {(dirty || metaDirty) && <small className="wf-unsaved" title={metaDirty ? '应用设置有未保存的更改' : '草稿有未保存的更改'}>
            {metaDirty && !dirty ? '设置未保存' : '未保存'}
          </small>}
        </div>
        <div className="wf-toolbar-actions">
          {workspaceId && appId && <MemoryManagement workspaceId={workspaceId} appId={appId} />}
          <button className="btn btn-secondary btn-sm" disabled={runBusy || publishing}
            title="保存工作流草稿" onClick={() => void handleSave()}>
            {saving ? <LoaderCircle className="wf-run-spin" size={15} /> : <Save size={15} />}{saving ? '保存中…' : '保存'}
          </button>
          <button className="btn btn-secondary btn-sm" aria-pressed={showRunPanel}
            title={showRunPanel ? '收起调试面板' : '打开调试面板'} onClick={() => setShowRunPanel(!showRunPanel)}>
            <PanelRight size={15} />调试
          </button>
          <button className={running ? 'btn btn-danger btn-sm' : 'btn btn-primary btn-sm'}
            onClick={running ? handleStopRun : handleRun}
            disabled={saving || attachments.uploading || publishing || (running && (!currentRunId || stopping)) ||
              (!running && showRunPanel && (attachments.blocked || attachmentMismatch))}>
            {running ? <Square size={13} /> : <Play size={14} />}
            {attachments.uploading ? '准备中…' : running ? (stopping ? '结束中…' : '结束运行') : '运行'}
          </button>
          {workspaceId && appId && <PublishMenu
            workspaceId={workspaceId} appId={appId} disabled={runBusy}
            responseSettings={startNode} dirty={dirty} publishing={publishing} onPublish={handlePublish} />}
        </div>
      </header>
      {saveError && <div className="wf-save-error" role="alert">
        <CircleAlert size={16} aria-hidden />
        <span><strong>草稿保存失败</strong> {saveError}</span>
        <button type="button" className="wf-icon" aria-label="关闭保存提示" onClick={() => setSaveError('')}><X size={16} /></button>
      </div>}
      <div className="wf-workspace">
        <WorkflowBoard graph={graph} templates={nodeObjects} selected={selectedNodeId}
          settings={settingsPanel} onSettings={panel => {
            setSelectedNodeId(null)
            setShowRunPanel(false)
            setSettingsPanel(current => current === panel ? null : panel)
          }}
          onChange={setGraph} onSelect={selectNode} onCenter={id => setReveal({ id, explicit: true })}
          locate={locateFailure} reveal={reveal}
          failures={activeFailures} inputFailures={startFailures} progress={progress}
          running={running} follow={followRun} followId={followId} onFollow={setFollowRun} />
        {selectedNode && (
          <NodeEditorPanel key={selectedNode.id}
            node={selectedNode}
            imageNotice={attachmentAccess.notice}
            failure={activeFailures.get(selectedNode.id)}
            locating={reveal?.id === selectedNode.id}
            nodeObjects={nodeObjects}
            providers={providers}
            workspaceId={workspaceId ?? ''}
            graph={graph}
            onUpdate={updateSelectedNode}
            onProvidersUpdated={setProviders}
            onClose={() => setSelectedNodeId(null)}
          />
        )}
        {showRunPanel && (
          <aside className={`wf-run-panel${runPanelFullscreen ? ' wf-run-panel--fullscreen' : ''}`}
            aria-labelledby="wf-run-panel-title">
            <header className="wf-run-panel-header">
              <div className="wf-run-panel-heading">
                <Terminal size={17} aria-hidden />
                <h2 className="wf-run-panel-title" id="wf-run-panel-title">工作流调试</h2>
              </div>
              <div className="wf-run-panel-header-actions">
                <button
                  type="button"
                  className="wf-run-panel-icon-btn wf-run-panel-size"
                  aria-label={runPanelFullscreen ? '退出全屏' : '全屏'}
                  title={runPanelFullscreen ? '退出全屏' : '全屏'}
                  aria-pressed={runPanelFullscreen}
                  onClick={() => setRunPanelFullscreen((value) => !value)}
                >
                  {runPanelFullscreen ? <Minimize2 size={16} aria-hidden /> : <Maximize2 size={16} aria-hidden />}
                </button>
                <button
                  type="button"
                  className="wf-run-panel-icon-btn"
                  aria-label="收起调试面板"
                  title="收起调试面板"
                  onClick={() => setShowRunPanel(false)}
                >
                  <X size={17} aria-hidden />
                </button>
              </div>
            </header>
            <div className="wf-run-panel-body">
              {(startPanelOutputs.length > 0 || fileInputs.length > 0 || showConversationReset || configuredForImages || configuredForFiles || attachmentMismatch) && (
                <section className="wf-run-inputs" aria-labelledby="wf-run-inputs-title" {...(!fileInputs.length && attachments.dropZone(runBusy || !canAttach, selectFiles))}>
                  <div className="wf-run-inputs-head">
                    <h3 id="wf-run-inputs-title" className="wf-run-inputs-title">开始节点输入</h3>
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
                        <RotateCcw size={13} aria-hidden />重新开始对话
                      </button>
                    )}
                  </div>
                  {startPanelOutputs.map((o, i) => {
                    const failure = startFailures.get(o.name)
                    return (
                      <div key={o.name} className="form-group">
                        <label className="wf-run-field-label" htmlFor={`wf-start-${i}`}>
                          <span>{o.name}</span>
                          <code>{o.type}</code>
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
                        <div className="wf-run-field-label">
                          <span>{field.name}</span>
                          <code>{field.type}</code>
                        </div>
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
                </section>
              )}
              <section className="wf-run-logs" aria-labelledby="wf-run-logs-title">
                <div className="wf-run-logs-head">
                  <h3 id="wf-run-logs-title" className="wf-run-logs-title">执行记录</h3>
                  {running && (
                    <button type="button" className="wf-run-follow" aria-pressed={followRun}
                      onClick={() => setFollowRun((value) => !value)}>
                      <LocateFixed size={13} aria-hidden />跟随节点
                    </button>
                  )}
                </div>
                <div className="wf-run-logs-body" ref={logsBodyRef} onScroll={({ currentTarget: el }) => {
                  followLogs.current = el.scrollHeight - el.clientHeight - el.scrollTop < 40
                }}>
                  {runNodeEvents.length === 0 && !runStreamText && runErrors.length === 0 && !runFinished ? (
                    <div className="wf-run-empty" role="status">
                      {running ? <LoaderCircle size={21} className="wf-run-spin" aria-hidden /> :
                        <ListTree size={21} aria-hidden />}
                      <span>{running ? '等待节点启动' : '运行后将在此显示节点状态和输出'}</span>
                    </div>
                  ) : (
                    <>
                      {runNodeEvents.length > 0 && (
                        <ol className="wf-run-node-list">
                          {runNodeEvents.map((nd) => {
                            const failure = runFailures.get(nd.node_id)
                            const expanded = expandedNodes.has(nd.node_id) && nd.status !== 'running'
                            const hasOutputs = Boolean(nd.outputs && Object.keys(nd.outputs).length > 0)
                            const details = nd.status !== 'running' && (hasOutputs || Boolean(nd.error && nd.error !== failure?.message))
                            const row = (
                              <>
                                <span className={`wf-run-node-status wf-run-node-status--${nd.status}`}>
                                  {nd.status === 'running' ? <LoaderCircle size={14} className="wf-run-spin" aria-hidden /> :
                                    nd.status === 'succeeded' ? <Check size={14} aria-hidden /> :
                                      nd.status === 'canceled' ? <Square size={13} aria-hidden /> :
                                        <CircleAlert size={14} aria-hidden />}
                                  <span className="wf-run-sr-only">
                                    {nd.status === 'running' ? '执行中' : nd.status === 'succeeded' ? '已完成' :
                                      nd.status === 'canceled' ? '已取消' : '失败'}
                                  </span>
                                </span>
                                <span className="wf-run-node-identity">
                                  <span className="wf-run-node-title" title={nd.title}>{nd.title}</span>
                                  <span className="wf-run-node-type">{workflowNodeTypeLabel(nd.node_type)}</span>
                                </span>
                                {nd.elapsed_time != null && <span className="wf-run-node-time">{nd.elapsed_time.toFixed(2)} s</span>}
                                {details && <ChevronRight size={14} aria-hidden
                                  className={`wf-run-node-chevron ${expanded ? 'wf-run-node-chevron--open' : ''}`} />}
                              </>
                            )
                            return (
                              <li key={nd.node_id} className={`wf-run-node-card wf-run-node-card--${nd.status}`}>
                                {details ? (
                                  <button type="button" className="wf-run-node-header wf-run-node-toggle"
                                    aria-expanded={expanded} aria-controls={`wf-run-node-details-${nd.node_id}`}
                                    onClick={() => setExpandedNodes((previous) => {
                                      const next = new Set(previous)
                                      if (next.has(nd.node_id)) next.delete(nd.node_id)
                                      else next.add(nd.node_id)
                                      return next
                                    })}>
                                    {row}
                                  </button>
                                ) : (
                                  <div className="wf-run-node-header">{row}</div>
                                )}
                                {failure && (
                                  <div className="wf-run-failure" role="alert">
                                    <span>{failure.message}</span>
                                    {graph.nodes.some((n) => n.id === nd.node_id) && (
                                      <button type="button" onClick={() => locateFailure(nd.node_id)}>
                                        <LocateFixed size={14} aria-hidden />定位节点
                                      </button>
                                    )}
                                  </div>
                                )}
                                {details && (
                                  <div id={`wf-run-node-details-${nd.node_id}`} className="wf-run-node-body" hidden={!expanded}>
                                    {expanded && nd.error && nd.error !== failure?.message &&
                                      <div className="wf-run-node-error">{nd.error}</div>}
                                    {expanded && hasOutputs && (
                                      <pre className="wf-run-node-outputs">
                                        {JSON.stringify(nd.outputs, (_key, value) =>
                                          typeof value === 'string' ? value.replace(/<think>[\s\S]*?<\/think>\s*/g, '').trim() : value, 2)}
                                      </pre>
                                    )}
                                  </div>
                                )}
                              </li>
                            )
                          })}
                        </ol>
                      )}
                      {(streamParsed.thinking || streamParsed.content) && (
                        <div className="wf-run-stream">
                          <h4 className="wf-run-stream-label"><MessageSquare size={14} aria-hidden />模型输出</h4>
                          {streamParsed.thinking && (
                            <div className="wf-run-think">
                              <button
                                type="button"
                                className="wf-run-think-header"
                                aria-expanded={thinkExpanded}
                                aria-controls="wf-run-reasoning"
                                onClick={() => setThinkExpanded((v) => !v)}
                              >
                                <Brain size={15} className="wf-run-think-icon" aria-hidden />
                                <span className="wf-run-think-title">
                                  {running && streamParsed.isThinking ? '思考中…' : '思考过程'}
                                </span>
                                <ChevronRight size={14} aria-hidden
                                  className={`wf-run-node-chevron ${thinkExpanded ? 'wf-run-node-chevron--open' : ''}`} />
                              </button>
                              <div id="wf-run-reasoning" className="wf-run-think-body" hidden={!thinkExpanded}>
                                {thinkExpanded && streamParsed.thinking}
                              </div>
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
                      {runFinished && runFields && (
                        <div className="wf-run-stream">
                          <h4 className="wf-run-stream-label"><Braces size={14} aria-hidden />返回字段</h4>
                          <pre className="wf-run-node-outputs">{JSON.stringify(runFields, null, 2)}</pre>
                        </div>
                      )}
                      {runErrors.map((err, i) => (
                        <div key={i} className="wf-run-error-msg" role="alert">
                          <CircleAlert size={15} aria-hidden /><span>{err}</span>
                        </div>
                      ))}
                    </>
                  )}
                </div>
              </section>
            </div>
            <footer className="wf-run-panel-footer">
              <span className="wf-run-summary" role="status"
                data-state={running ? 'running' : runFinished ? 'succeeded' : undefined}>
                {running ? <><LoaderCircle size={14} className="wf-run-spin" aria-hidden />运行中</> :
                  runFinished ? <><CircleCheck size={14} aria-hidden />运行完成</> : null}
              </span>
              <button type="button" className={`btn btn-sm ${running ? 'btn-secondary' : 'btn-primary'}`}
                onClick={running ? handleStopRun : handleRun}
                disabled={saving || attachments.uploading || publishing ||
                  (running ? !currentRunId || stopping : attachments.blocked || attachmentMismatch)}>
                {running ? <Square size={13} aria-hidden /> : <Play size={14} aria-hidden />}
                {attachments.uploading ? '准备附件中…' : saving ? '保存中…' :
                  running ? (stopping ? '结束中…' : '结束运行') : '运行草稿'}
              </button>
            </footer>
          </aside>
        )}
        {settingsPanel === 'api' && <aside className="wf-settings wf-api-settings" aria-label="API 设置">
          <header><Plug size={17} aria-hidden /><h2>API 设置</h2>
            <button type="button" className="wf-icon" aria-label="关闭 API 设置" onClick={() => setSettingsPanel(null)}>
              <X size={17} aria-hidden />
            </button>
          </header>
          <div className="wf-settings-content">
            {startNode ? <div className="form-group">
              <ApiResponseMode settings={startNode} onChange={flags => {
                setGraph(current => current && updateWorkflowNode(current, startNode.id, flags))
              }} />
            </div> : <p className="text-muted">缺少开始节点，无法配置 API 响应方式。</p>}
          </div>
        </aside>}
        {settingsPanel === 'app' && <aside className="wf-settings" aria-label="应用设置">
          <header><Settings2 size={17} /><h2>应用设置</h2>
            <button className="wf-icon" aria-label="关闭应用设置" onClick={() => setSettingsPanel(null)}><X size={17} /></button>
          </header>
          <div className="wf-settings-content">
              <div className="wf-settings-card">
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
                    disabled={savingAppEdit || !metaDirty}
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
                    disabled={savingAppEdit || !metaDirty}
                    onClick={() => void handleSaveAppMeta()}
                  >
                    {savingAppEdit ? '保存中…' : '保存设置'}
                  </button>
                </div>
              </div>

              <div className="wf-settings-card wf-danger-zone">
                <h3><Trash2 size={15} />删除智能体</h3>
                <p className="text-muted">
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
        </aside>}
      </div>
      <ConfirmDialog open={confirmLeave} title="放弃更改并离开？"
        description={'「' + title + '」有尚未保存的更改，离开后这些更改将丢失。'}
        confirmText="放弃并离开" cancelText="继续编辑" variant="danger"
        onCancel={() => setConfirmLeave(false)} onConfirm={() => navigate('/apps')} />
      <ConfirmDialog open={confirmStop} title="结束本次运行？"
        description={'将停止「' + title + '」的本次调试，已经执行的操作不会撤销。'}
        confirmText="结束运行" cancelText="继续运行" variant="danger"
        onCancel={() => setConfirmStop(false)} onConfirm={() => void stopRun()} />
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
