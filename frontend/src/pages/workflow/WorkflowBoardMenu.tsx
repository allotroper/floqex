import { useId, useLayoutEffect, useRef, useState, type KeyboardEvent } from 'react'
import { ChevronRight, Focus, Plus, Settings2, Trash2, Unlink } from 'lucide-react'
import type { WorkflowEdge, WorkflowNode, WorkflowNodePosition as Point } from '@/api/workflow'
import CanvasContextMenu, { type CanvasMenuAnchor } from '@/components/CanvasContextMenu'
import { addableTemplates } from './display'
import { NodeGlyph, workflowNodeTypeLabel } from './NodeGlyph'

export type Removal = { node: WorkflowNode } | { edge: WorkflowEdge }
export type WorkflowMenuTarget = CanvasMenuAnchor & (Removal | { point: Point })
type AddMenuTarget = CanvasMenuAnchor & { point: Point }

export function nodeSubmenuPlacement(
  parent: { x: number; y: number; width: number; height: number },
  viewport: { width: number; height: number },
  contentHeight: number,
) {
  const inset = 6
  const overlap = 1
  const preferredWidth = 196
  const right = viewport.width - parent.x - parent.width - inset + overlap
  const left = parent.x - inset + overlap
  const sideRoom = Math.max(right, left)
  if (sideRoom >= 152) {
    const opensRight = right >= preferredWidth || right >= left
    const width = Math.min(preferredWidth, opensRight ? right : left)
    const maxHeight = viewport.height - inset * 2
    return {
      width, maxHeight,
      left: opensRight ? parent.width - overlap : overlap - width,
      top: Math.max(inset - parent.y, Math.min(0, viewport.height - inset - parent.y - Math.min(contentHeight, maxHeight))),
    }
  }

  // Use the space above or below the first level when there is no room at its side.
  const below = viewport.height - parent.y - parent.height - inset + overlap
  const above = parent.y - inset + overlap
  const opensBelow = below >= contentHeight || below >= above
  const maxHeight = Math.max(0, opensBelow ? below : above)
  const width = Math.min(preferredWidth, viewport.width - inset * 2)
  return {
    width, maxHeight,
    left: Math.min(0, viewport.width - inset - parent.x - width),
    top: opensBelow ? parent.height - overlap : overlap - Math.min(contentHeight, maxHeight),
  }
}

function AddNodeSubmenu({ target, templates, add }: {
  target: AddMenuTarget
  templates: WorkflowNode[]
  add: (node: WorkflowNode) => void
}) {
  const [expanded, setExpanded] = useState<{ target: AddMenuTarget; focus: boolean }>()
  const open = expanded?.target === target
  const trigger = useRef<HTMLButtonElement>(null)
  const submenu = useRef<HTMLDivElement>(null)
  const submenuId = useId()
  const list = addableTemplates(templates)

  useLayoutEffect(() => {
    const panel = submenu.current
    if (!panel) return
    const root = panel.parentElement!
    const rootRect = root.getBoundingClientRect()
    const canvasRect = root.parentElement!.getBoundingClientRect()
    // Absolute offsets inside the root start at its padding edge.
    const offset = nodeSubmenuPlacement({
      x: rootRect.left - canvasRect.left, y: rootRect.top - canvasRect.top,
      width: rootRect.width, height: rootRect.height,
    }, canvasRect, panel.scrollHeight + panel.offsetHeight - panel.clientHeight)
    panel.style.width = offset.width + 'px'
    panel.style.maxHeight = offset.maxHeight + 'px'
    panel.style.left = offset.left - root.clientLeft + 'px'
    panel.style.top = offset.top - root.clientTop + 'px'
    if (expanded?.focus) {
      const first = panel.querySelector<HTMLButtonElement>('button:enabled') ?? panel
      first.focus({ preventScroll: true })
    }
  }, [expanded, target])

  function returnToParent(event: KeyboardEvent) {
    event.preventDefault()
    event.stopPropagation()
    setExpanded(undefined)
    trigger.current?.focus({ preventScroll: true })
  }

  return <>
    <button type="button" className="wf-context-trigger" role="menuitem" ref={trigger}
      aria-haspopup="menu" aria-expanded={open} aria-controls={open ? submenuId : undefined}
      onPointerEnter={event => {
        if (event.pointerType === 'mouse' && !open) setExpanded({ target, focus: false })
      }}
      onClick={() => setExpanded({ target, focus: true })}
      onKeyDown={event => {
        if (event.key === 'ArrowRight') {
          event.preventDefault()
          setExpanded({ target, focus: true })
        } else if (event.key === 'Escape' && open) {
          returnToParent(event)
        }
      }}>
      <Plus size={16} aria-hidden />添加节点<ChevronRight size={14} aria-hidden className="wf-context-chevron" />
    </button>
    {open && <div id={submenuId} ref={submenu} className="wf-context-menu wf-context-submenu"
      role="menu" aria-label="节点类型" tabIndex={-1} onKeyDown={event => {
        if (event.key === 'ArrowLeft' || event.key === 'Escape') returnToParent(event)
      }}>
      {list.map(template => {
        const name = workflowNodeTypeLabel(template.slug, template.name)
        return <button type="button" role="menuitem" key={template.slug} onClick={() => add(template)}>
          <NodeGlyph node={template} /><span title={name}>{name}</span>
        </button>
      })}
      {!list.length && <button type="button" role="menuitem" disabled>暂无可用节点</button>}
    </div>}
  </>
}

export default function WorkflowBoardMenu({ target, templates, close, add, inspect, center, remove }: {
  target: WorkflowMenuTarget
  templates: WorkflowNode[]
  close: () => void
  add: (node: WorkflowNode, point: Point) => void
  inspect: (id: string) => void
  center: (id: string) => void
  remove: (item: Removal) => void
}) {
  const label = 'node' in target ? '节点操作' : 'edge' in target ? '连线操作' : '画布操作'
  const title = 'node' in target ? target.node.name || '未命名节点' : label

  function dismiss() {
    close()
    target.origin.focus({ preventScroll: true })
  }
  if ('point' in target) {
    return <CanvasContextMenu className="wf-context-menu wf-context-menu--palette" label={label} anchor={target} close={close}>
      <AddNodeSubmenu target={target} templates={templates} add={template => {
        dismiss()
        add(template, target.point)
      }} />
    </CanvasContextMenu>
  }

  return <CanvasContextMenu className="wf-context-menu" label={label} anchor={target} close={close}>
    <strong title={title}>{title}</strong>
    {'edge' in target ? (
      <button type="button" role="menuitem" className="wf-remove" onClick={() => { dismiss(); remove({ edge: target.edge }) }}>
        <Unlink size={16} aria-hidden />移除连线
      </button>
    ) : <>
      <button type="button" role="menuitem" onClick={() => { dismiss(); inspect(target.node.id) }}>
        <Settings2 size={16} aria-hidden />节点设置
      </button>
      <button type="button" role="menuitem" onClick={() => { dismiss(); center(target.node.id) }}>
        <Focus size={16} aria-hidden />居中显示
      </button>
      {target.node.slug !== 'start' && target.node.slug !== 'end' &&
        <button type="button" role="menuitem" className="wf-remove" onClick={() => { dismiss(); remove({ node: target.node }) }}>
          <Trash2 size={16} aria-hidden />删除节点
        </button>}
    </>}
  </CanvasContextMenu>
}
