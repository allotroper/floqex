import { Fragment, useCallback, useId, useLayoutEffect, useMemo, useRef, useState, type MouseEvent, type PointerEvent } from 'react'
import { createPortal } from 'react-dom'
import { Bot, ChevronDown, GripVertical, Maximize2, Minimize2, Minus, Network, Plus, Route, Scan, Workflow, X } from 'lucide-react'
import type { HarnessDraft, HarnessRun, WorkflowSpec } from '@/api/harness'
import ConfirmDialog from '@/components/ConfirmDialog'
import { showToast } from '@/utils/toast'
import type { NodeEdit } from './WorkflowNodeInspector'
import { bindingKey, disconnectedNodes, graphLayout, roleKey, type GraphNode, type Link, type Point } from './graphLayout'
import { GraphNodeCard, nodeName } from './GraphNodeCard'
import { graphRun, graphStepStatus } from './graphRun'
import { connectNodes, disconnectNodes } from './boardActions'
import { useBoardView } from './useBoardView'
import BoardContextMenu, { isDeleteKey, type MenuTarget } from './BoardContextMenu'
import NodeRunDetails from './NodeRunDetails'
import ConnectionDialog, { type Connection } from './ConnectionDialog'
import './role-graph.css'

interface Props {
  draft: HarnessDraft
  specs: WorkflowSpec[]
  selected: string
  selectedBinding?: string
  onSelect: (id: string) => void
  onChange: (draft: HarnessDraft) => void
  onArrange: (draft: HarnessDraft, inspect?: NodeEdit) => void
  onAddRole: (at?: Point) => void
  onAddWorkflow: (at?: Point) => void
  onPending: (id: string) => void
  onRemove: (key: string) => void
  onEdit: (edit: NodeEdit) => void
  disabled: boolean
  debug: boolean
  staleRun?: boolean
  run?: HarnessRun
  onDebug: (show: boolean) => void
}

type Wire = { type: 'wire'; node: GraphNode; input: boolean }
type Action = { type: 'pan' | 'workflow' | 'role' } | { type: 'move'; node: GraphNode } | Wire
type Drag = Action & { pointer: number; start: Point; anchor: Point }
type Confirmation = { title: string; description: string; action: string; apply: () => void }
const grid = (x: number) => Math.round(x / 8) * 8
const templates = [
  { type: 'role', label: '角色', icon: Bot, hint: '添加独立角色，手动连线' },
  { type: 'workflow', label: '工作流', icon: Workflow, hint: '选择已发布的工作流' },
] as const

function connectable(n: GraphNode) {
  return !!n.binding && n.target.stage !== 'manual'
}

export default function RoleGraph({
  draft, specs, selected, selectedBinding, onSelect, onChange, onArrange, onAddRole, onAddWorkflow, onPending, onEdit, onRemove, disabled, run, debug, staleRun, onDebug,
}: Props) {
  const { root_role, roles, layout } = draft
  const all = [root_role, ...roles]
  const current = all.find(r => r.id === selected) ?? root_role
  const [confirm, setConfirm] = useState<Confirmation>()
  const [connection, setConnection] = useState<Connection>()
  const [menu, setMenu] = useState(false)
  const [context, setContext] = useState<MenuTarget>()
  const closeContext = useCallback(() => setContext(undefined), [])
  const [wide, setWide] = useState(false)
  const [wire, setWire] = useState<Wire>()
  const [preview, setPreview] = useState<{ action: Drag; at: Point; target?: GraphNode }>()
  const [move, setMove] = useState<{id: string; point: Point}>()
  const [detail, setDetail] = useState<string>()
  const marker = useId().replace(/:/g, '')
  const drag = useRef<Drag>()
  const moved = useRef(false)
  const dock = useRef<HTMLDivElement>(null)
  const base = useMemo(() => graphLayout(draft), [draft])
  const missing = useMemo(() => disconnectedNodes(draft), [draft])
  const incomplete = new Set(missing.map(n => n.key))
  const { nodes, links } = useMemo(() => move ? graphLayout(draft, move) : base, [draft, move, base])
  const byId = new Map(nodes.map(n => [n.key, n]))
  const statuses = new Map(nodes.map(n => [n.key, run && graphRun(run, n.target).status]))
  const manualStep = run?.steps.find(step => !step.parent_id && step.workflow?.phase === 'manual')
  const direct = run && manualStep && graphStepStatus(run, manualStep) === 'succeeded' && statuses.get(roleKey(root_role.id)) === 'idle'
    && (run.status === 'succeeded' || run.steps.some(step => !step.parent_id && step.workflow?.phase.endsWith('_post')))
  const activeKey = selectedBinding ? bindingKey(selectedBinding) : roleKey(current.id)
  const inspect = detail && byId.get(detail)
  const focusKey = run ? nodes.find(n => statuses.get(n.key) === 'running')?.key : activeKey
  const { viewport, view, setCamera, zoom, boardPoint } = useBoardView(base.nodes, focusKey)
  const { scale } = view
  const locked = disabled || !!run
  const label = (key: string) => byId.has(key) ? nodeName(byId.get(key)!) : ''
  const connector = preview?.action.type === 'wire' ? preview.action : wire
  const source = connector && byId.get(connector.node.key)

  function connectionState(link: Link, dest: GraphNode) {
    if (!run) return
    const origin = byId.get(link.from)
    const src = origin?.role?.id ?? origin?.target.from
    if (link.returning && origin && dest.role) return graphRun(run, { ...origin.target, from: dest.role.id }, 'connection').status
    if (link.kind === 'tool') return graphRun(run, { ...dest.target, roleId: src }, 'connection').status
    if (link.kind === 'delegate' && dest.role && src) return graphRun(run, { ...dest.target, from: src }, 'connection').status
    if (manualStep && link.kind === 'sequence' && link.from === roleKey(root_role.id) && statuses.get(link.from) === 'idle') return 'idle'
    if (dest.target.manualBindingId) return graphRun(run, dest.target, 'connection').status
    return statuses.get(link.to)
  }

  function resetDrag() {
    drag.current = undefined
    setMove(undefined)
    setPreview(undefined)
  }
  function cancel() {
    resetDrag()
    setWire(undefined)
    setMenu(false)
    closeContext()
  }
  useLayoutEffect(() => { setDetail(undefined); cancel() }, [run?.run_id, disabled])
  useLayoutEffect(() => { setConnection(undefined); closeContext() }, [draft, locked, closeContext])
  useLayoutEffect(() => { setWide(false); cancel() }, [debug])
  useLayoutEffect(() => {
    function close(e: globalThis.PointerEvent) {
      if (menu && !dock.current?.contains(e.target as Node)) setMenu(false)
    }
    function escape(e: KeyboardEvent) {
      if (e.key !== 'Escape' || e.defaultPrevented || confirm || connection || detail || document.querySelector('[aria-modal=true]')) return
      if (menu || wire || drag.current) {
        e.preventDefault()
        cancel()
        if (menu) dock.current?.querySelector('button')?.focus()
      } else if (wide) setWide(false)
    }
    document.addEventListener('pointerdown', close)
    document.addEventListener('keydown', escape)
    return () => {
      document.removeEventListener('pointerdown', close)
      document.removeEventListener('keydown', escape)
    }
  }, [menu, wire, wide, confirm, connection, detail])

  function add(type: 'workflow' | 'role', point?: Point) {
    if (locked) return
    cancel()
    if (type === 'role') onAddRole(point)
    else onAddWorkflow(point)
  }
  function addAt(type: 'role' | 'workflow', at: Point) {
    setCamera(view)
    add(type, { x: grid(at.x - 105), y: grid(at.y - (type === 'role' ? 39 : 56)) })
  }
  function removable(n: GraphNode) {
    return !locked && !debug && (!!n.binding || !!n.role && n.role.id !== root_role.id)
  }
  function openContext(e: MouseEvent<HTMLElement>, n?: GraphNode) {
    if (locked || debug || !n && (e.target as Element).closest('button,.rg-connection')) return
    e.preventDefault()
    e.stopPropagation()
    const point = boardPoint(e)
    cancel()
    setContext({
      x: e.clientX, y: e.clientY, point, origin: e.currentTarget,
      node: n && { key: n.key, name: nodeName(n), removable: removable(n) },
    })
  }
  function remove(key: string) {
    const node = byId.get(key)
    if (!node || !removable(node) || confirm || connection) return
    cancel()
    onRemove(key)
  }
  function disconnect(link: Link) {
    if (locked || !link.removable) return
    cancel()
    const result = disconnectNodes(draft, link.from, link.to)
    if ('error' in result) return showToast(result.error)
    setConfirm({
      title: '断开「' + label(link.from) + ' → ' + label(link.to) + '」？',
      description: link.kind === 'tool'
        ? '此角色将失去该节点的调用权限。保留工作流节点、参数和其他角色的连线。'
        : '保留两侧节点和参数配置。请在调试或发布前重新连接所有节点。',
      action: '断开连线', apply: () => onArrange(result.draft),
    })
  }
  function configure(link: Link) {
    if (locked || !link.removable) return
    if (!link.trigger) return disconnect(link)
    cancel()
    setConnection({ source: byId.get(link.from)!, target: byId.get(link.to)!, link })
  }
  function connect(origin: Wire, target: GraphNode) {
    cancel()
    if (locked) return
    const [from, to] = origin.input ? [target.key, origin.node.key] : [origin.node.key, target.key]
    const upstream = byId.get(from)
    const downstream = byId.get(to)
    if (!upstream || !downstream) return
    const existing = links.find(l => l.from === from && l.to === to && l.trigger)
    if (existing) return configure(existing)
    const piece = downstream.pending ? draft.pending_workflows?.find(row =>
      !row.from && row.workflows[0]?.id === downstream.binding?.id) : undefined
    // Entry links choose when a branch starts. Internal links and delivery
    // always run in order, even if drawn backwards from the input port.
    const callable = downstream.target.stage === 'tools'
    if (upstream.role && !upstream.role.app_id && (downstream.role || callable || piece && piece.to !== 'end')) {
      const auto = connectNodes(draft, from, to, specs, 'sequence')
      const demand = connectNodes(draft, from, to, specs, 'on_demand')
      if ('error' in auto && 'error' in demand) return showToast(auto.error)
      return setConnection({ source: upstream, target: downstream })
    }
    const result = connectNodes(draft, from, to, specs, piece?.to === 'end' ? 'sequence' : undefined)
    if ('error' in result) return showToast(result.error)
    if (result.draft === draft) return showToast('「' + label(from) + '」已连接到「' + label(to) + '」', 'success')
    onArrange(result.draft)
  }
  function port(n: GraphNode, input: boolean) {
    const available = connectable(n) || !!n.role || n.key === (input ? 'end' : 'start')
    if (locked || !available || (!input && n.role?.app_id)) return null
    const action: Wire = { type: 'wire', node: n, input }
    const active = source?.key === n.key && connector?.input === input
    return <button type="button" className={input ? 'rg-port rg-input' : 'rg-port rg-output'}
      aria-label={input ? '连接到「' + nodeName(n) + '」' : '从「' + nodeName(n) + '」连接'} aria-pressed={active}
      title={input ? '输入端 · 拖到上游节点' : '输出端 · 拖到下游节点'}
      style={{ left: input ? n.x : n.x + n.w, top: n.y + n.h / 2 }}
      onPointerDown={e => begin(e, action)}
      onClick={() => {
        if (connector && connector.input !== input) connect(connector, n)
        else setWire(active ? undefined : action)
      }} />
  }
  function activate(n: GraphNode) {
    if (run) return setDetail(n.key)
    if (connector) return connect(connector, n)
    if (n.pending && n.binding) {
      setWide(false)
      return onPending(n.binding.id)
    }
    if (n.role) {
      setWide(false)
      return onSelect(n.role.id)
    }
    if (n.binding && n.target.stage) {
      setWide(false)
      const previous = links.find(l => l.to === n.key && !l.returning)
      const next = links.find(l => l.from === n.key)
      return onEdit({ roleId: n.target.roleId, from: n.target.from, stage: n.target.stage, bindingId: n.binding.id,
        pathLabel: previous && next ? label(previous.from) + ' → ' + label(next.to) : undefined })
    }
    setWire({ type: 'wire', node: n, input: n.key === 'end' })
  }
  function reposition(id: string, point: Point) {
    setCamera(view)
    onChange({ ...draft, layout: { ...layout, [id]: point } })
  }

  function begin(event: PointerEvent<HTMLElement>, action: Action) {
    if (event.button !== 0 || !event.isPrimary || drag.current) return
    if (action.type !== 'pan' && locked) return
    if (action.type === 'pan' && (event.target as Element).closest('button,[role=button]')) return
    if (wire && action.type === 'move') return
    event.stopPropagation()
    const anchor = action.type === 'move' ? { x: action.node.x, y: action.node.y } : { x: view.x, y: view.y }
    event.currentTarget.setPointerCapture(event.pointerId)
    drag.current = { ...action, pointer: event.pointerId, start: { x: event.clientX, y: event.clientY }, anchor }
  }

  function aim(action: Drag, at: Point) {
    const target = action.type === 'wire' ? base.nodes.find(n => n.key !== action.node.key &&
      at.x >= n.x - 18 && at.x <= n.x + n.w + 10 && at.y >= n.y && at.y <= n.y + n.h) : undefined
    return { action, at, target }
  }
  function motion(event: PointerEvent<HTMLElement>) {
    const d = drag.current
    if (!d || d.pointer !== event.pointerId) return
    const dx = event.clientX - d.start.x
    const dy = event.clientY - d.start.y
    if (!moved.current && Math.hypot(dx, dy) < 5) return
    moved.current = true
    if (d.type === 'pan') {
      setCamera({ x: d.anchor.x + dx, y: d.anchor.y + dy, scale })
      return
    }
    const p = boardPoint(event)
    setPreview(aim(d, p))
    if (d.type === 'move') {
      setCamera(view)
      setMove({ id: d.node.layoutId!, point: { x: grid(d.anchor.x + dx / scale), y: grid(d.anchor.y + dy / scale) } })
    }
  }
  function finish(event: PointerEvent<HTMLElement>) {
    const d = drag.current
    if (!d || d.pointer !== event.pointerId) return
    resetDrag()
    if (d.type === 'pan' && !moved.current) setWire(undefined)
    if (!moved.current || locked || d.type === 'pan') return
    const at = boardPoint(event)
    if (!at.inside) return
    const { target } = aim(d, at)
    if (d.type === 'wire') {
      if (target) connect(d, target)
      else showToast('请拖到目标节点，松开鼠标完成连接')
      return
    }
    if (d.type === 'move') {
      return reposition(d.node.layoutId!, {
        x: grid(d.anchor.x + (event.clientX - d.start.x) / scale),
        y: grid(d.anchor.y + (event.clientY - d.start.y) / scale),
      })
    }
    addAt(d.type, at)
  }

  function nudge(n: GraphNode, key: string) {
    const delta: Record<string, number[]> = { ArrowLeft: [-16, 0], ArrowRight: [16, 0], ArrowUp: [0, -16], ArrowDown: [0, 16] }
    if (!delta[key] || !n.layoutId || locked) return false
    const [dx, dy] = delta[key]
    reposition(n.layoutId, { x: n.x + dx, y: n.y + dy })
    return true
  }
  const hint = source ? (connector?.input ? '选择上游节点，按 Esc 取消' : '选择下游节点，按 Esc 取消') : ''
  const ghost = preview?.action.type === 'workflow' || preview?.action.type === 'role'

  return <section className="role-graph" aria-label="任务编排画布" data-wide={wide}
    onPointerDownCapture={() => { moved.current = false }}
    onPointerMove={motion} onPointerUp={finish} onPointerCancel={cancel}
    onLostPointerCapture={e => { if (drag.current?.pointer === e.pointerId) resetDrag() }}
    onClickCapture={e => { if (e.detail && moved.current) { e.preventDefault(); e.stopPropagation() } }}>
    <header>
      <span className="rg-heading"><Route size={16} aria-hidden />任务编排</span>
      <div className="rg-legend"><span>依次执行</span><span>按需调用</span></div>
      {run ? <button type="button" className="rg-back" onClick={() => { setWide(false); onDebug(false) }}>返回编辑</button>
        : <div ref={dock} className="rg-dock">
          <button type="button" className="rg-add" aria-label="添加节点" aria-expanded={menu} disabled={disabled}
            onClick={() => { cancel(); setMenu(!menu) }}><Plus size={16} aria-hidden />添加节点<ChevronDown size={15} aria-hidden /></button>
          {menu && <div className="rg-palette" role="group" aria-label="选择节点类型" data-dragging={ghost}>
            <div>点击添加或拖到画布</div>
            {templates.map(({ type, icon: Icon, label, hint }) => <button type="button" key={type}
              className={'rg-template rg-template-' + type} aria-label={label} disabled={type === 'role' && roles.length >= 16}
              onPointerDown={e => begin(e, { type })}
              onClick={() => add(type)}>
              <i><Icon size={18} aria-hidden /></i>
              <span><strong>{label}</strong><small>{hint}</small></span>
              <GripVertical size={15} aria-hidden />
            </button>)}
          </div>}
        </div>}
      <button type="button" className="he-icon rg-expand" aria-label={wide ? '退出大画布' : '展开画布'} title={wide ? '退出大画布' : '展开画布'}
        onClick={() => { setWide(!wide); setCamera('fit') }}>
        {wide ? <Minimize2 size={16} /> : <Maximize2 size={16} />}
      </button>
    </header>
    <div className="rg-scene">
      <div className="rg-viewport" ref={viewport} tabIndex={-1} onContextMenu={e => openContext(e)}
        onPointerDown={e => begin(e, { type: 'pan' })}
        data-connecting={!!source}
        style={{ backgroundPosition: view.x + 'px ' + view.y + 'px', backgroundSize: Math.max(9, 20 * scale) + 'px ' + Math.max(9, 20 * scale) + 'px' }}>
        <div className="rg-board" style={{ transform: 'translate(' + view.x + 'px,' + view.y + 'px) scale(' + scale + ')' }}>
          <svg className="rg-links" width="1" height="1" overflow="visible">
            <defs>
              <marker id={marker} markerWidth="7" markerHeight="7" refX="6.5" refY="3.5" orient="auto">
                <path d="M0 0 L7 3.5 L0 7Z" fill="context-stroke" />
              </marker>
            </defs>
            {links.map(link => {
              const { from, to, kind } = link
              const dest = byId.get(to)
              if (!dest) return null
              const state = connectionState(link, dest)
              const active = state && state !== 'idle'
              const bypass = direct && manualStep.workflow?.binding_id === dest.target.bindingId && link.directPath
              const clickable = link.removable && !locked && !connector && !move
              const title = (link.trigger ? '设置连线' : '断开') + '「' + label(from) + ' → ' + label(to) + '」'
              return <g key={from + '/' + to} className="rg-connection" data-from={from} data-to={to} data-trigger={link.trigger}>
                <path d={bypass || link.path} className={'rg-edge rg-' + kind} data-conditional={link.conditional}
                  data-returning={link.returning}
                  data-lit={!!active || (!run && (from === activeKey || to === activeKey))}
                  data-state={state} markerEnd={'url(#' + marker + ')'}>
                  {link.returning && <title>{label(from)} 的结果返回{label(to)}</title>}
                </path>
                {clickable && <path d={link.path} className="rg-edge-hit" role="button" aria-label={title} tabIndex={0}
                  onClick={() => configure(link)} onKeyDown={e => {
                    if (e.key === 'Enter' || e.key === ' ' || isDeleteKey(e)) {
                      e.preventDefault()
                      if (e.key === 'Delete' || e.key === 'Backspace') disconnect(link)
                      else configure(link)
                    }
                  }}><title>{link.trigger ? (link.conditional ? '按需调用' : '依次执行') + ' · 点击设置连线' : title}</title></path>}
              </g>
            })}
            {preview?.action.type === 'wire' && source && <path className="rg-wire"
              d={'M' + (source.x + (connector?.input ? 0 : source.w)) + ' ' + (source.y + source.h / 2)
                + ' L' + preview.at.x + ' ' + preview.at.y} markerEnd={'url(#' + marker + ')'} />}
          </svg>
          {nodes.map(n => {
            const name = nodeName(n)
            const moving = move?.id && move.id === n.layoutId
            const receiving = preview?.target?.key === n.key
            return <Fragment key={n.key}>
              <button type="button" className={'rg-node rg-' + n.target.kind}
                data-key={n.key} data-state={statuses.get(n.key)} data-incomplete={incomplete.has(n.key)} data-moving={moving}
                data-receiving={receiving} data-draggable={!!n.layoutId && !locked}
                aria-pressed={n.key === (run ? detail : activeKey)} title={name + ' · ' + (run ? '查看执行记录'
                  : n.key === 'start' || n.key === 'end' ? '拖动卡片调整位置，拖动圆点连线' : '点击查看，拖动调整位置')}
                disabled={disabled && !run} style={{ left: n.x, top: n.y, width: n.w, height: n.h }}
                aria-keyshortcuts={removable(n) ? 'Backspace Delete' : undefined}
                data-context={context?.node?.key === n.key || undefined}
                onContextMenu={e => openContext(e, n)}
                onClick={e => {
                  e.currentTarget.focus({ preventScroll: true })
                  activate(n)
                }}
                onPointerDown={n.layoutId ? e => begin(e, { type: 'move', node: n }) : undefined}
                onKeyDown={e => {
                  if (isDeleteKey(e) && removable(n)) {
                    e.preventDefault()
                    if (!drag.current && !connector) remove(n.key)
                  } else if (nudge(n, e.key)) e.preventDefault()
                }}>
                <GraphNodeCard node={n} draft={draft} specs={specs} run={run} />
                {(locked || !connectable(n) && !!n.binding) && n.key !== 'start' && <i className="rg-in" aria-hidden />}
              </button>
              {!moving && port(n, true)}
              {!moving && port(n, false)}
            </Fragment>
          })}
          {ghost && preview && <div className="rg-ghost" style={{ left: preview.at.x, top: preview.at.y }}>
            {preview.action.type === 'role' ? <Bot size={17} /> : <Workflow size={17} />}
            {preview.action.type === 'role' ? '角色' : '工作流'}
          </div>}
        </div>
      </div>
      {context && !locked && !debug && <BoardContextMenu target={context} full={roles.length >= 16}
        add={addAt} remove={remove} close={closeContext} />}
      {hint && <div className="rg-hint" role="status"><span>{hint}</span>
        <button type="button" aria-label="取消操作" onClick={cancel}><X size={14} /></button></div>}
      <div className="rg-zoom" aria-label="画布控制">
        <button type="button" aria-label="缩小" title="缩小" disabled={scale <= .08} onClick={() => zoom(scale - .1)}><Minus size={15} /></button>
        <button type="button" title="恢复 100%" onClick={() => zoom(1)}>{Math.round(scale * 100)}%</button>
        <button type="button" aria-label="放大" title="放大" disabled={scale >= 2} onClick={() => zoom(scale + .1)}><Plus size={15} /></button>
        <button type="button" aria-label="适应画布" title="适应画布" onClick={() => setCamera('fit')}><Scan size={15} /></button>
        <button type="button" disabled={locked} aria-label="自动布局" title="自动布局" onClick={() => {
          if (Object.keys(layout ?? {}).length) onChange({ ...draft, layout: {} })
          setCamera('fit')
        }}><Network size={15} /></button>
        {staleRun && <span>调试记录与草稿版本不同</span>}
      </div>
      {run && inspect && <NodeRunDetails key={inspect.key} run={run} target={inspect.target} name={nodeName(inspect)}
        close={() => setDetail(undefined)} />}
    </div>
    {run ? <footer className="rg-running"><Route size={16} />调试路径 · 点击节点查看执行记录
      <button type="button" onClick={() => { setWide(false); onDebug(true) }}>调试面板</button></footer> :
      <footer>
        {missing.length > 0 && <span className="rg-warning" title={missing.map(n => n.name).join('、')}>
          {missing.length} 个节点待连接
        </span>}
        <span>拖动圆点连线，点击连线设置执行方式。右键添加或删除节点，选中后按退格键删除。</span>
      </footer>}
    {connection && !locked && <ConnectionDialog {...connection} draft={draft} specs={specs}
      close={() => setConnection(undefined)} disconnect={disconnect} apply={(next, inspect) => {
        if (inspect) setWide(false)
        onArrange(next, inspect)
      }} />}
    {confirm && createPortal(<ConfirmDialog open variant="danger" title={confirm.title} description={confirm.description}
      confirmText={confirm.action} onConfirm={() => { setConfirm(undefined); confirm.apply() }}
      onCancel={() => setConfirm(undefined)} />, document.body)}
  </section>
}
