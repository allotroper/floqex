import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { Plus, RefreshCw, Search, ShieldCheck, Workflow, X } from 'lucide-react'
import type { WorkflowSpec } from '@/api/harness'
import type { useWorkflows } from './WorkflowForm'
import './workflows.css'
import './workflow-picker.css'

type Props = {
  catalog: ReturnType<typeof useWorkflows<'catalog'>>
  onPick: (spec: WorkflowSpec) => void
  onClose: () => void
}

function WorkflowOption({ spec, pick }: { spec: WorkflowSpec; pick: () => void }) {
  const detailId = useId()
  const parameters = spec.inputs?.map(field => field.name) ?? []
  const checks = spec.outputs?.filter(field => field.type === 'bool').map(field => field.name) ?? []
  const Icon = checks.length ? ShieldCheck : Workflow
  return <button type="button" className="hw-option" onClick={pick}
    aria-label={'添加「' + spec.name + '」'} aria-describedby={detailId}>
    <span className="hw-option-icon"><Icon size={18} aria-hidden /></span>
    <span className="hw-option-details">
      <strong title={spec.name}>{spec.name}</strong>
      {spec.description && <span title={spec.description}>{spec.description}</span>}
      <span id={detailId} className="hw-option-fields">
        <span title={parameters.join('、')}>{parameters.length ? '自定义参数 ' + parameters.length + ' · ' + parameters.join('、') : '仅需正文'}</span>
        {!!checks.length && <span title={checks.join('、')}>可校验 · {checks.join('、')}</span>}
      </span>
    </span>
    <Plus size={17} aria-hidden />
  </button>
}

export default function WorkflowPicker({ catalog, onPick, onClose }: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const search = useRef<HTMLInputElement>(null)
  const picked = useRef(false)
  const [query, setQuery] = useState('')
  const term = query.trim().toLowerCase()
  // The catalog also contains older versions pinned to existing nodes.
  const matches = catalog.items.filter(item => item.current && (!term ||
    item.name.toLowerCase().includes(term) || item.description?.toLowerCase().includes(term) ||
    [...(item.inputs ?? []), ...(item.outputs ?? [])].some(field => field.name.toLowerCase().includes(term))))

  useLayoutEffect(() => {
    const el = dialog.current!
    el.showModal()
    search.current?.focus()
    return () => el.close()
  }, [])

  function pick(item: WorkflowSpec) {
    if (catalog.loading || catalog.error || picked.current) return
    picked.current = true
    onPick(item)
  }
  function keyDown(event: KeyboardEvent<HTMLDialogElement>) {
    event.stopPropagation()
    if (event.nativeEvent.isComposing || event.defaultPrevented) return
    if (event.key === 'Escape') {
      event.preventDefault()
      onClose()
      return
    }
    if (event.key === 'Enter' && event.target === search.current && matches.length === 1) {
      event.preventDefault()
      pick(matches[0])
      return
    }
    if (event.key !== 'ArrowDown' && event.key !== 'ArrowUp') return
    const buttons = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>('.hw-option'))
    const index = buttons.indexOf(event.target as HTMLButtonElement)
    if (!buttons.length || (index < 0 && event.target !== search.current)) return
    event.preventDefault()
    const next = event.key === 'ArrowDown' ? index + 1 : index < 0 ? buttons.length - 1 : index - 1
    const target = buttons[next] ?? search.current
    target?.focus()
  }

  return createPortal(<dialog className="hw-dialog hw-catalog" aria-label="选择工作流" aria-modal="true"
    ref={dialog} onKeyDown={keyDown} onCancel={event => { event.preventDefault(); onClose() }}
    onClick={event => { event.stopPropagation(); if (event.target === event.currentTarget) onClose() }}>
    <div className="hw-catalog-window">
      <header>
        <Workflow size={18} aria-hidden />
        <h2>选择工作流</h2>
        <button type="button" aria-label="关闭" onClick={onClose}><X size={18} aria-hidden /></button>
      </header>
      <div className="hw-catalog-search">
        <Search size={16} aria-hidden />
        <input ref={search} type="text" value={query} aria-label="搜索工作流" autoComplete="off"
          placeholder="搜索工作流名称、说明或参数" onChange={e => setQuery(e.target.value)} />
        {query && <button type="button" aria-label="清空搜索" onClick={() => { setQuery(''); search.current?.focus() }}>
          <X size={15} aria-hidden />
        </button>}
      </div>
      <div className="hw-catalog-meta">
        <span role="status">{term ? '搜索结果' : '已发布工作流'}{!catalog.loading && !catalog.error && ' · ' + matches.length}</span>
        <button type="button" onClick={catalog.retry} disabled={catalog.loading} aria-label="刷新工作流列表">
          <RefreshCw size={13} aria-hidden />刷新
        </button>
      </div>
      <div className="hw-catalog-list">
        {catalog.loading ? <div role="status">正在加载工作流…</div>
          : catalog.error ? <div role="alert">{catalog.error}<button type="button" onClick={catalog.retry}>重试</button></div>
          : !matches.length ? <div role="status">{term ? '没有匹配的工作流，请尝试其他关键词。' : '暂无可添加的工作流，请先在当前工作空间发布工作流。'}</div>
          : matches.map(spec => <WorkflowOption key={spec.app_id} spec={spec} pick={() => pick(spec)} />)}
      </div>
      <footer>点击工作流添加到画布，再拖动节点的圆点连线。</footer>
    </div>
  </dialog>, document.body)
}
