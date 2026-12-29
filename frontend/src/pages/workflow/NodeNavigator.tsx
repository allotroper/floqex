import { useEffect, useRef, useState } from 'react'
import { ArrowLeft, ChevronRight, CircleAlert, CircleCheck, GripVertical, LoaderCircle, PanelLeftClose, Plug, Plus, Search, Settings2, X } from 'lucide-react'
import type { WorkflowNode, WorkflowRunNode } from '@/api/workflow'
import { NodeGlyph, workflowNodeTypeLabel } from './NodeGlyph'
import { addableTemplates } from './display'

export type WorkflowSettingsPanel = 'app' | 'api'

interface NavigatorProps {
  nodes: WorkflowNode[]
  templates: WorkflowNode[]
  selected: string | null
  settings: WorkflowSettingsPanel | null
  library: boolean
  onLibrary: (value: boolean) => void
  onClose: () => void
  onSelect: (id: string) => void
  onAdd: (template: WorkflowNode) => void
  onSettings: (panel: WorkflowSettingsPanel) => void
  onDrag: (node?: WorkflowNode) => void
  progress: Map<string, WorkflowRunNode>
  failed: (id: string) => boolean
}

const descriptions: Record<string, string> = {
  llm: '根据提示词生成内容',
  intent_recognition: '按用户意图选择分支',
  file_read: '解析文件正文和图片文字',
  knowledge_base: '从知识库检索资料',
  memory_read: '查询会话记忆',
  memory_write: '保存会话记忆',
  output_message: '向用户发送结果',
  code: '运行自定义脚本',
}

export default function NodeNavigator({ nodes, templates, selected, settings, library, onLibrary, onClose,
  onSelect, onAdd, onSettings, onDrag, progress, failed }: NavigatorProps) {
  const [query, setQuery] = useState('')
  const search = useRef<HTMLInputElement>(null)
  const active = useRef<HTMLButtonElement>(null)
  const list = library ? addableTemplates(templates) : nodes
  const term = query.trim().toLowerCase()
  const results = list.filter(n => [n.name, n.slug, workflowNodeTypeLabel(n.slug), library ? descriptions[n.slug] : n.id]
    .some(s => s?.toLowerCase().includes(term)))
  useEffect(() => {
    setQuery('')
    if (library) search.current?.focus()
  }, [library])
  useEffect(() => {
    if (!library) active.current?.scrollIntoView({ block: 'nearest' })
  }, [selected, library])
  return <aside className="wf-navigator" aria-label={library ? '节点库' : '工作流导航'}>
    <header>
      {library && <button className="wf-icon" onClick={() => onLibrary(false)} aria-label="返回流程节点"><ArrowLeft size={16} /></button>}
      <h2>{library ? '节点库' : '流程节点'} <small>{list.length}</small></h2>
      {!library && <button className="wf-icon" title="打开节点库" aria-label="打开节点库" onClick={() => onLibrary(true)}><Plus size={17} /></button>}
      <button className="wf-icon" title="收起侧栏" aria-label="收起侧栏" onClick={onClose}><PanelLeftClose size={16} /></button>
    </header>
    <div className="wf-node-search">
      <Search size={15} aria-hidden />
      <input ref={search} placeholder={library ? '搜索节点类型' : '搜索节点'} aria-label={library ? '搜索节点类型' : '搜索节点'}
        value={query} onChange={e => setQuery(e.target.value)} onKeyDown={e => {
          if (e.nativeEvent.isComposing) return
          if (e.key === 'Escape' && query) { e.stopPropagation(); setQuery('') }
          if (e.key === 'Enter' && results.length === 1) {
            if (library) onAdd(results[0])
            else onSelect(results[0].id)
          }
        }} />
      {query && <button className="wf-icon" aria-label="清空搜索" onClick={() => { setQuery(''); search.current?.focus() }}><X size={14} /></button>}
    </div>
    <div className="wf-node-list">
      {library && <p className="wf-list-help">点击添加或拖到画布</p>}
      {results.map(node => {
        const state = progress.get(node.id)
        const type = workflowNodeTypeLabel(node.slug)
        const name = library ? node.name || type : node.name || '未命名节点'
        const summary = library ? descriptions[node.slug] || node.description : name !== type ? type : ''
        return <button key={library ? node.slug : node.id} className="wf-row" title={name}
          ref={!library && node.id === selected ? active : undefined}
          draggable={library} onDragStart={event => {
            if (!library) return
            event.dataTransfer.setData('application/x-floqex-node', node.slug)
            event.dataTransfer.effectAllowed = 'copy'
            onDrag(node)
          }} onDragEnd={() => onDrag()}
          aria-pressed={library ? undefined : selected === node.id}
          onClick={() => library ? onAdd(node) : onSelect(node.id)}>
          <NodeGlyph node={node} />
          <span className="wf-row-text"><strong>{name}</strong>{summary && <small>{summary}</small>}</span>
          {library ? <GripVertical size={14} /> : failed(node.id) ? <CircleAlert size={15} className="wf-error-icon" aria-label="运行失败" />
            : state?.status === 'running' ? <LoaderCircle size={15} className="wf-run-spin" aria-label="运行中" />
              : state?.status === 'succeeded' ? <CircleCheck size={15} className="wf-success-icon" aria-label="已完成" />
                : selected === node.id ? <ChevronRight size={14} /> : null}
        </button>
      })}
      {!results.length && <p className="wf-list-help" role="status">{term ? '没有匹配的节点' : '暂无可用节点'}</p>}
    </div>
    <footer>
      <button type="button" className="wf-row" aria-pressed={settings === 'app'} onClick={() => onSettings('app')}>
        <Settings2 size={17} aria-hidden />应用设置<ChevronRight size={14} aria-hidden />
      </button>
      <button type="button" className="wf-row" aria-pressed={settings === 'api'} onClick={() => onSettings('api')}>
        <Plug size={17} aria-hidden />API 设置<ChevronRight size={14} aria-hidden />
      </button>
    </footer>
  </aside>
}
