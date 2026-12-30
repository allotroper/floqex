import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { createPortal } from 'react-dom'
import { ArrowLeft, Check, ChevronDown, ChevronRight, FileText, Files } from 'lucide-react'
import type { WorkflowAttachmentSource, WorkflowNode, WorkflowNodeInput } from '@/api/workflow'
import { NodeGlyph } from './NodeGlyph'
import './attachment-source-select.css'

interface Props {
  source?: WorkflowAttachmentSource
  options: { node: WorkflowNode; fields: WorkflowNodeInput[] }[]
  onChange: (value: WorkflowAttachmentSource) => void
  disabled?: boolean
  label?: string
  placeholder?: string
  emptyMessage?: string
}

export default function AttachmentSourceSelect({
  source, options, onChange, disabled, label = '附件来源', placeholder, emptyMessage = '暂无可选上游节点',
}: Props) {
  const id = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const popup = useRef<HTMLDivElement>(null)
  const [open, setOpen] = useState(false)
  const [stage, setStage] = useState<string>()
  const [active, setActive] = useState(0)
  const expanded = open && !disabled
  const picked = options.find(option => option.node.id === stage)
  const availableFields = picked?.node.slug === 'file_read' ? [] : picked?.fields ?? []
  const selectedNode = options.find(option => option.node.id === source?.node_id)
  const selectedField = selectedNode?.fields.find(field => field.name === source?.field)
  const selectedLabel = selectedField ? selectedNode?.node.name + ' · ' + selectedField.name : undefined
  const count = picked ? availableFields.length + 1 : options.length

  function show(last = false) {
    if (disabled) return
    setStage(undefined)
    setActive(last ? options.length - 1 : 0)
    setOpen(true)
  }

  function back() {
    setActive(Math.max(0, options.findIndex(option => option.node.id === stage)))
    setStage(undefined)
  }

  function choose(index: number) {
    if (!picked) {
      const node = options[index]?.node
      if (!node) return
      setStage(node.id)
      setActive(node.slug !== 'file_read' && options[index].fields.length ? 1 : 0)
      return
    }
    if (index === 0) {
      back()
      return
    }
    const field = availableFields[index - 1]
    if (!field) return
    setOpen(false)
    onChange({ node_id: picked.node.id, field: field.name })
  }

  function keyDown(event: KeyboardEvent<HTMLButtonElement>) {
    if (event.nativeEvent.isComposing) return
    const key = event.key
    if (key === 'Tab') {
      setOpen(false)
      return
    }
    if (!expanded && !['ArrowDown', 'ArrowUp', 'Enter', ' '].includes(key)) return
    if (!['ArrowDown', 'ArrowUp', 'ArrowLeft', 'ArrowRight', 'Home', 'End', 'Enter', 'Escape', ' '].includes(key)) return
    event.preventDefault()
    event.stopPropagation()
    if (!expanded) show(key === 'ArrowUp')
    else if (key === 'Escape') picked ? back() : setOpen(false)
    else if (!count) return
    else if (key === 'ArrowLeft' && picked) back()
    else if (key === 'Enter' || key === ' ' || (key === 'ArrowRight' && !picked)) choose(active)
    else if (key === 'Home') setActive(0)
    else if (key === 'End') setActive(count - 1)
    else if (key === 'ArrowDown' || key === 'ArrowUp') {
      setActive(Math.min(count - 1, Math.max(0, active + (key === 'ArrowDown' ? 1 : -1))))
    }
  }

  useLayoutEffect(() => {
    const button = trigger.current
    const list = popup.current
    if (!expanded || !button || !list) return
    const scrollArea = button.closest('.wf-editor-scroll')
    function position() {
      if (!button || !list) return
      const r = button.getBoundingClientRect()
      const frame = scrollArea?.getBoundingClientRect()
      const vh = document.documentElement.clientHeight
      const vw = document.documentElement.clientWidth
      if (!r.width || r.top >= Math.min(vh, frame?.bottom ?? vh) || r.bottom <= Math.max(0, frame?.top ?? 0)) {
        setOpen(false)
        return
      }
      const width = Math.min(Math.max(r.width, 190), vw - 16)
      const below = vh - r.bottom - 12
      const above = r.top - 12
      const up = below < Math.min(280, list.scrollHeight + 2) && above > below
      list.style.width = width + 'px'
      list.style.left = Math.max(8, Math.min(r.left, vw - width - 8)) + 'px'
      list.style.maxHeight = Math.max(0, Math.min(280, up ? above : below)) + 'px'
      list.style.top = up ? 'auto' : r.bottom + 4 + 'px'
      list.style.bottom = up ? vh - r.top + 4 + 'px' : 'auto'
    }
    function outside(event: PointerEvent) {
      if (event.target instanceof Node && !button?.contains(event.target) && !list?.contains(event.target)) {
        setOpen(false)
      }
    }
    position()
    const observer = new ResizeObserver(position)
    observer.observe(button)
    window.addEventListener('resize', position)
    window.addEventListener('scroll', position, true)
    document.addEventListener('pointerdown', outside, true)
    return () => {
      observer.disconnect()
      window.removeEventListener('resize', position)
      window.removeEventListener('scroll', position, true)
      document.removeEventListener('pointerdown', outside, true)
    }
  }, [expanded, stage, count])

  useLayoutEffect(() => {
    if (expanded && active >= 0 && active < count) {
      document.getElementById(id + '-' + active)?.scrollIntoView({ block: 'nearest' })
    }
  }, [id, expanded, active, stage, count])

  return <div className={disabled ? 'tf-select tf-select--disabled' : 'tf-select'}>
    <button ref={trigger} type="button" role="combobox" aria-label={label}
      disabled={disabled} aria-expanded={expanded} aria-controls={expanded ? id : undefined}
      aria-activedescendant={expanded && active >= 0 && active < count ? id + '-' + active : undefined}
      className={'tf-select-trigger' + (expanded ? ' tf-select-trigger--open' : '')}
      title={selectedLabel} onKeyDown={keyDown} onBlur={() => setOpen(false)}
      onClick={() => expanded ? setOpen(false) : show()}>
      <span className={'tf-select-label' + (selectedLabel ? '' : ' tf-select-label--placeholder')}>
        {selectedLabel ?? placeholder ?? '选择上游节点和字段'}
      </span>
      <ChevronDown className="tf-select-arrow" size={16} aria-hidden />
    </button>
    {expanded && createPortal(
      <div id={id} className="tf-select-dropdown tf-select-popup wf-attachment-source-menu" role="listbox"
        aria-label={picked ? '选择字段' : '选择节点'} ref={popup}
        onMouseDown={event => event.preventDefault()} onClick={event => event.stopPropagation()}>
        <div className="wf-varref-popup-title" role="presentation">{picked ? picked.node.name + ' · 选择字段' : '选择节点'}</div>
        {!count && <div className="tf-select-empty" role="status">{emptyMessage}</div>}
        {picked ? <>
          <div id={id + '-0'} role="option" aria-selected={false} data-highlighted={active === 0}
            className="tf-select-option" onClick={() => choose(0)}>
            <ArrowLeft size={15} aria-hidden /><span className="wf-varref-item-name">返回选择节点</span>
          </div>
          {!availableFields.length && <div className="tf-select-empty" role="status">该节点没有可选的文件字段</div>}
          {availableFields.map((field, index) => {
            const FieldIcon = field.type === 'array[file]' ? Files : FileText
            const selected = source?.node_id === picked.node.id && source?.field === field.name
            return <div id={id + '-' + (index + 1)} key={field.name} role="option" aria-selected={selected}
              data-highlighted={active === index + 1} className="tf-select-option" onClick={() => choose(index + 1)}>
              <FieldIcon size={16} aria-hidden />
              <span className="wf-varref-item-name" title={field.name}>{field.name}</span>
              <span className="tf-select-hint">{field.type === 'array[file]' ? '文件列表' : '文件'}</span>
              {selected && <Check size={16} aria-hidden />}
            </div>
          })}
        </> : options.map(({ node }, index) => (
          <div id={id + '-' + index} key={node.id} role="option" aria-selected={false}
            data-highlighted={active === index} className="tf-select-option" onClick={() => choose(index)}>
            <NodeGlyph node={node} />
            <span className="wf-varref-item-name" title={node.name}>{node.name}</span>
            <ChevronRight size={16} aria-hidden />
          </div>
        ))}
      </div>, trigger.current?.closest('dialog[open]') ?? document.body)}
  </div>
}
