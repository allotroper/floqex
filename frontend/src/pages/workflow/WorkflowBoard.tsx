import { useCallback, useEffect, useRef, useState, type PointerEvent } from 'react'
import {
  LayoutDashboard, LocateFixed, Maximize, Minus, MousePointer2, Network, PanelLeftOpen,
  Plus, Undo2, X,
} from 'lucide-react'
import { createsWorkflowCycle, fileReaderName,
  type WorkflowGraph, type WorkflowNode, type WorkflowNodePosition as Point } from '@/api/workflow'
import ConfirmDialog from '@/components/ConfirmDialog'
import { showToast } from '@/utils/toast'
import type { NodeFailure } from '../workflowFailures'
import type { workflowProgress } from '../WorkflowRunProgress'
import { arrangeWorkflow, GRID_SIZE, MAX_ZOOM, MIN_ZOOM, NODE_H, NODE_W, workflowNodePosition } from './layout'
import { boardPoint, useWorkflowView } from './useWorkflowView'
import BoardCard from './BoardCard'
import BoardEdges from './BoardEdges'
import NodeNavigator, { type WorkflowSettingsPanel } from './NodeNavigator'
import WorkflowBoardMenu, { type Removal, type WorkflowMenuTarget } from './WorkflowBoardMenu'

interface Props {
  graph: WorkflowGraph
  templates: WorkflowNode[]
  selected: string | null
  settings: WorkflowSettingsPanel | null
  onSettings: (panel: WorkflowSettingsPanel) => void
  onChange: (graph: WorkflowGraph) => void
  onSelect: (id: string | null) => void
  onCenter: (id: string) => void
  locate: (id: string) => void
  reveal: { id: string; explicit: boolean } | null
  failures: Map<string, NodeFailure>
  inputFailures: Map<string, NodeFailure>
  progress: ReturnType<typeof workflowProgress>
  running: boolean
  follow: boolean
  followId?: string
  onFollow: (follow: boolean) => void
}
type Gesture = {
  pointer: number
  origin: Point
  action: { type: 'pan' } | { type: 'drag'; id: string; at: Point } | { type: 'connect'; id: string }
}

export default function WorkflowBoard({ graph, templates, selected, settings, onSettings,
  onChange, onSelect, onCenter, locate, reveal, failures, inputFailures, progress, running, follow, followId, onFollow }: Props) {
  const [compact, setCompact] = useState(() => window.matchMedia('(max-width: 1040px)').matches)
  const [collapsed, setCollapsed] = useState(false)
  const [drawer, setDrawer] = useState(false)
  const [library, setLibrary] = useState(false)
  const [menu, setMenu] = useState<WorkflowMenuTarget>()
  const closeMenu = useCallback(() => setMenu(undefined), [])
  const [removal, setRemoval] = useState<Removal>()
  const [arranged, setArranged] = useState<{ before: WorkflowGraph; after: WorkflowGraph }>()
  const [source, setSource] = useState<string>()
  const [wire, setWire] = useState<{ id: string; to: Point }>()
  const gesture = useRef<Gesture>()
  const moving = useRef(false)
  const [dragged, setDragged] = useState<WorkflowNode>()
  const pause = () => onFollow(false)
  const navOpen = compact ? drawer : !collapsed
  const { nodes, edges } = graph
  const { viewport, view, center, heights, nodeRef, zoomTo, setCamera } =
    useWorkflowView(nodes, selected, followId, reveal, moving, pause)

  useEffect(() => {
    const media = window.matchMedia('(max-width: 1040px)')
    const resize = () => { setCompact(media.matches); setDrawer(false) }
    media.addEventListener('change', resize)
    return () => media.removeEventListener('change', resize)
  }, [])

  function closeNav() {
    if (compact) setDrawer(false)
    else setCollapsed(true)
    setLibrary(false)
  }
  function openNav(showLibrary: boolean) {
    if (compact) setDrawer(true)
    else setCollapsed(false)
    setLibrary(showLibrary)
  }
  function fit() {
    pause()
    setCamera('fit')
  }
  function select(id: string | null) {
    setDrawer(false)
    setSource(undefined)
    if (id) pause()
    onSelect(id)
  }
  function pick(id: string) {
    select(id)
    onCenter(id)
  }
  function add(template: WorkflowNode, point?: Point) {
    const first = nodes.length === 1 ? nodes[0] : undefined
    const nextToStart = first?.position && {
      x: first.position.x + NODE_W * 1.5 + 80,
      y: first.position.y + (heights[first.id] || NODE_H) / 2,
    }
    const node: WorkflowNode = {
      ...structuredClone(template),
      id: crypto.randomUUID(),
      ...(template.slug === 'file_read' && {
        attachment_source: undefined, operation: 'extract', text_only_output: true, include_images: false, include_files: true,
        inputs: { data: [] }, outputs: { data: [{ name: 'text', type: 'array' }] },
        name: fileReaderName(new Set(nodes.map(n => n.name))),
      }),
      position: workflowNodePosition(nodes, heights, point ?? nextToStart ?? boardPoint(view, center)),
    }
    if (point || !nextToStart) setCamera(view)
    else setCamera(undefined)
    onChange({ ...graph, nodes: [...nodes, node] })
    setLibrary(false)
    select(node.id)
  }
  function arrange() {
    const next = arrangeWorkflow(graph, heights)
    if (next !== graph) {
      setArranged({ before: graph, after: next })
      onChange(next)
    }
    fit()
  }
  function remove() {
    if (!removal) return
    if ('node' in removal) {
      const id = removal.node.id
      onChange({ ...graph, nodes: nodes.filter(n => n.id !== id),
        edges: edges.filter(e => e.from_node_id !== id && e.to_node_id !== id) })
      if (id === selected) select(null)
      if (id === source) setSource(undefined)
    } else onChange({ ...graph, edges: edges.filter(e => e !== removal.edge) })
    setRemoval(undefined)
  }

  function connect(from: string, to: string) {
    setSource(undefined)
    if (from === to || edges.some(e => e.from_node_id === from && e.to_node_id === to)) return
    if (createsWorkflowCycle(graph, from, to)) {
      showToast('该连线会使节点循环依赖，请检查流程连线和附件来源。', 'error')
      return
    }
    onChange({ ...graph, edges: [...edges, { from_node_id: from, to_node_id: to }] })
  }
  function portClick(id: string, output: boolean) {
    if (output) setSource(prev => prev === id ? undefined : id)
    else if (source) connect(source, id)
  }

  useEffect(() => {
    const keydown = (e: KeyboardEvent) => {
      if (menu || e.defaultPrevented || document.querySelector('dialog[open], .modal-backdrop, [role=dialog], [role=listbox]')) return
      if (e.key === 'Escape') {
        if (source || wire) { gesture.current = undefined; moving.current = false; setSource(undefined); setWire(undefined) }
        else if (drawer) closeNav()
        else if (library) setLibrary(false)
        else if ((selected || settings) && !(e.target instanceof Element && e.target.closest('input, textarea, [contenteditable]'))) select(null)
        return
      }
      if (e.key !== 'Backspace' && e.key !== 'Delete') return
      if (e.target instanceof Element && e.target.closest('input, textarea, [contenteditable], [role=combobox], .wf-run-panel, .wf-editor-panel')) return
      const node = nodes.find(n => n.id === selected)
      if (!node || node.slug === 'start' || node.slug === 'end') return
      e.preventDefault()
      setRemoval({ node })
    }
    window.addEventListener('keydown', keydown)
    return () => window.removeEventListener('keydown', keydown)
  })

  function openMenu(target: WorkflowMenuTarget) {
    gesture.current = undefined
    moving.current = false
    setWire(undefined)
    setSource(undefined)
    pause()
    setMenu(target)
  }

  function openPalette(x: number, y: number) {
    openMenu({ x, y, origin: viewport.current!, point: localPoint({ clientX: x, clientY: y }) })
  }

  function localPoint(e: { clientX: number; clientY: number }) {
    const rect = viewport.current!.getBoundingClientRect()
    return boardPoint(view, { x: e.clientX - rect.left, y: e.clientY - rect.top })
  }
  function down(e: PointerEvent<HTMLDivElement>) {
    if (!e.isPrimary || e.button !== 0 || !(e.target instanceof Element)) return
    const target = e.target
    if (target.closest('.wf-context-menu, .wf-more, .wf-node-failure, button.wf-node-port, .wf-edge-hit')) return
    pause()
    const from = target.closest<HTMLElement>('[data-port-out]')?.dataset.portOut
    const to = target.closest<HTMLElement>('[data-port-in]')?.dataset.portIn
    if (to) { portClick(to, false); return }
    const id = target.closest<HTMLElement>('[data-node-id]')?.dataset.nodeId
    const node = id && nodes.find(n => n.id === id)
    if (source && !from && node && node.slug !== 'start') {
      connect(source, node.id)
      return
    }
    if (node && !from) setSource(undefined)
    gesture.current = {
      pointer: e.pointerId, origin: { x: e.clientX, y: e.clientY },
      action: from ? { type: 'connect', id: from } : node && node.position
        ? { type: 'drag', id: node.id, at: node.position } : { type: 'pan' },
    }
    e.currentTarget.setPointerCapture(e.pointerId)
  }
  function move(e: PointerEvent<HTMLDivElement>) {
    const g = gesture.current
    if (!g || g.pointer !== e.pointerId) return
    const dx = e.clientX - g.origin.x
    const dy = e.clientY - g.origin.y
    if (!moving.current && Math.hypot(dx, dy) < 4) return
    const action = g.action
    if (!moving.current) setCamera(view)
    moving.current = true
    if (action.type === 'pan') {
      g.origin = { x: e.clientX, y: e.clientY }
      setCamera(prev => {
        const current = typeof prev === 'object' ? prev : view
        return { ...current, x: current.x + dx, y: current.y + dy }
      })
    } else if (action.type === 'drag') {
      const position = { x: Math.round(action.at.x + dx / view.zoom), y: Math.round(action.at.y + dy / view.zoom) }
      onChange({ ...graph, nodes: nodes.map(node => node.id === action.id ? { ...node, position } : node) })
    } else setWire({ id: action.id, to: localPoint(e) })
  }
  function up(e: PointerEvent<HTMLDivElement>) {
    const g = gesture.current
    if (!g || g.pointer !== e.pointerId) return
    gesture.current = undefined
    const moved = moving.current
    moving.current = false
    setWire(undefined)
    if (e.type !== 'pointerup') return
    if (g.action.type === 'connect') {
      if (!moved) portClick(g.action.id, true)
      else {
        const target = document.elementFromPoint(e.clientX, e.clientY)?.closest<HTMLElement>('[data-node-id]')?.dataset.nodeId
        if (target && nodes.some(n => n.id === target && n.slug !== 'start')) connect(g.action.id, target)
        else setSource(undefined)
      }
    } else if (!moved) {
      if (g.action.type === 'drag') select(g.action.id)
      else if (source) setSource(undefined)
      else if (selected || settings) select(null)
    }
  }

  return <>
    {navOpen && <>
      {compact && !dragged && <button aria-label="关闭导航侧栏" className="wf-nav-scrim" onClick={closeNav} />}
      <NodeNavigator nodes={nodes} templates={templates} selected={selected} settings={settings}
        library={library} onLibrary={setLibrary} onClose={closeNav} onSelect={pick}
        onSettings={panel => { setDrawer(false); onSettings(panel) }} onAdd={add}
        onDrag={setDragged} progress={progress.nodes} failed={id => failures.has(id)} />
    </>}
    <section className="wf-board" aria-label="编排画布">
      <header className="wf-board-header">
        {!navOpen && <button className="wf-icon" aria-label="展开侧栏" title="展开侧栏" onClick={() => openNav(false)}><PanelLeftOpen size={17} /></button>}
        <h2><Network size={16} aria-hidden />编排画布</h2>
        <span className="wf-count">{nodes.length} 个节点 · {edges.length} 条连线</span>
        <div className="wf-board-tools">
          {arranged && graph === arranged.after && <button className="wf-icon" aria-label="撤销整理" title="撤销整理"
            onClick={() => { onChange(arranged.before); setArranged(undefined); fit() }}><Undo2 size={16} /></button>}
          <button className="wf-arrange" disabled={nodes.length < 2} title="自动整理节点位置" aria-label="整理布局" onClick={arrange}>
            <LayoutDashboard size={15} /><span>整理布局</span>
          </button>
          <button className="wf-add" aria-pressed={navOpen && library} onClick={() => {
            if (navOpen && library) setLibrary(false)
            else openNav(true)
          }}><Plus size={16} />添加节点</button>
        </div>
      </header>
      <div className="wf-canvas" ref={viewport} tabIndex={0} role="group" aria-label="工作流画布"
        aria-haspopup="menu" aria-keyshortcuts="Shift+F10"
        onContextMenu={e => {
          e.preventDefault()
          openPalette(e.clientX, e.clientY)
        }}
        onKeyDown={e => {
          if (e.target !== e.currentTarget || !(e.key === 'ContextMenu' || (e.shiftKey && e.key === 'F10'))) return
          e.preventDefault()
          const rect = e.currentTarget.getBoundingClientRect()
          openPalette(rect.left + center.x, rect.top + center.y)
        }}
        onPointerDown={down} onPointerMove={move} onPointerUp={up}
        onPointerCancel={up} onLostPointerCapture={up}
        onDragOver={e => { if (dragged) { e.preventDefault(); e.dataTransfer.dropEffect = 'copy' } }}
        onDrop={e => {
          if (!dragged) return
          e.preventDefault()
          add(dragged, localPoint(e))
          setDragged(undefined)
        }}
        style={{ backgroundPosition: view.x + 'px ' + view.y + 'px',
          backgroundSize: Math.max(10, GRID_SIZE * view.zoom) + 'px ' + Math.max(10, GRID_SIZE * view.zoom) + 'px' }}>
        <div className={'wf-canvas-grid' + (followId ? ' wf-canvas-grid--following' : '')}
          style={{ transform: 'translate(' + view.x + 'px,' + view.y + 'px) scale(' + view.zoom + ')' }}>
          <BoardEdges graph={graph} heights={heights} wire={wire} traversed={progress.traversed}
            hasFailure={id => failures.has(id)} onRemove={edge => setRemoval({ edge })}
            onMenu={(edge, anchor) => openMenu({ ...anchor, edge })} />
          {nodes.map(node => <BoardCard key={node.id} node={node} graph={graph} nodeRef={nodeRef(node.id)}
            selected={node.id === selected || !!menu && 'node' in menu && node.id === menu.node.id} event={progress.nodes.get(node.id)}
            failure={failures.get(node.id)} inputFailures={inputFailures}
            inspect={() => select(node.id)} locate={locate} connecting={node.id === (wire?.id ?? source)}
            onConnect={output => portClick(node.id, output)}
            onMenu={anchor => openMenu({ ...anchor, node })} />)}
        </div>
        {menu && <WorkflowBoardMenu target={menu} templates={templates} close={closeMenu}
          add={add} inspect={select} center={onCenter} remove={setRemoval} />}
      </div>
      <footer className="wf-board-footer">
        <div className="wf-zoom">
          <button className="wf-icon" title="缩小" aria-label="缩小" disabled={view.zoom <= MIN_ZOOM} onClick={() => zoomTo(view.zoom / 1.2)}><Minus size={16} /></button>
          <button className="wf-scale" title="恢复至 100%" aria-label="恢复原始比例" onClick={() => zoomTo(1)}>{view.zoom < .01 ? '<1' : Math.round(view.zoom * 100)}%</button>
          <button className="wf-icon" title="放大" aria-label="放大" disabled={view.zoom >= MAX_ZOOM} onClick={() => zoomTo(view.zoom * 1.2)}><Plus size={16} /></button>
          <button className="wf-icon" aria-label="适应画布" title="适应画布" onClick={fit}><Maximize size={15} /></button>
        </div>
        {source || wire ? <div className="wf-connection-hint" role="status">选择目标节点
          <button className="wf-icon" aria-label="取消连线" onClick={() => { setSource(undefined); setWire(undefined) }}><X size={14} /></button>
        </div> : running ? <button className="wf-follow" aria-pressed={follow} onClick={() => onFollow(!follow)}>
          <LocateFixed size={15} />{follow ? '跟随中' : '继续跟随'}
        </button> : <span className="wf-canvas-tip"><MousePointer2 size={13} />右键添加节点，拖动端口连线</span>}
      </footer>
    </section>
    <ConfirmDialog open={!!removal} variant="danger" title={removal && 'node' in removal ? '删除节点？' : '移除连线？'}
      description={removal && ('node' in removal
        ? '将删除「' + removal.node.name + '」和它的所有连线。引用该节点的变量需要重新配置。'
        : '将断开「' + nodes.find(n => n.id === removal.edge.from_node_id)?.name + '」到「' + nodes.find(n => n.id === removal.edge.to_node_id)?.name + '」的连线。')}
      confirmText={removal && 'node' in removal ? '删除' : '移除'} onCancel={() => setRemoval(undefined)} onConfirm={remove} />
  </>
}
