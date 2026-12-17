import { useId, useLayoutEffect, useRef, useState, type PointerEvent } from 'react'
import { ArrowRight, Bot, GitFork, Link2, Network, UserRound, X } from 'lucide-react'
import type { Delegation, HarnessDraft, Role } from '@/api/harness'
import Select from '@/components/Select'
import './role-graph.css'

interface Props {
  draft: HarnessDraft
  selected: string
  onSelect: (id: string) => void
  onChange: (draft: HarnessDraft) => void
  disabled: boolean
}

type Point = { x: number; y: number }
const width = 172
const height = 72
const column = width + 84
const row = height + 36
const pad = 24

// Place a shared child after its deepest parent. No progress means a cycle.
function levels(roles: Role[], edges: Delegation[]) {
  const result = new Map<string, number>()
  while (result.size < roles.length) {
    const before = result.size
    for (const { id } of roles) {
      if (result.has(id)) continue
      const parents = edges.filter(e => e.to === id)
      if (parents.every(e => result.has(e.from))) {
        result.set(id, Math.max(0, ...parents.map(e => result.get(e.from)! + 1)))
      }
    }
    if (before === result.size) return null
  }
  return result
}

function arrange(roles: Role[], edges: Delegation[], size: Point, saved: HarnessDraft['layout']) {
  const depth = levels(roles, edges)
  const columns: string[][] = []
  for (const { id } of roles) (columns[depth?.get(id) ?? 0] ??= []).push(id)
  const rows = Math.max(...columns.map(ids => ids.length))
  const left = Math.max(pad, Math.round((size.x - width - (columns.length - 1) * column) / 2))
  const top = Math.max(pad, Math.round((size.y - height - (rows - 1) * row) / 2))
  const points = new Map<string, Point>()
  for (const [id, p] of Object.entries(saved)) points.set(id, { x: Math.max(0, p.x), y: Math.max(0, p.y) })
  columns.forEach((ids, i) => ids.forEach((id, j) => {
    if (points.has(id)) return
    const x = left + i * column
    let y = top + (j + (rows - ids.length) / 2) * row
    // A newly added role must not cover an existing manually positioned one.
    while ([...points.values()].some(p => Math.abs(p.x - x) < width + 8 && Math.abs(p.y - y) < height + 8)) y += row
    points.set(id, { x, y })
  }))
  return points
}

function curve(a: Point, b: Point, positions: Point[]) {
  const dx = b.x - a.x
  const dy = b.y - a.y
  const horizontal = Math.abs(dx) >= width + 12 || Math.abs(dy) < height + 12
  const x = horizontal ? Math.sign(dx) * (width / 2 + 3) : 0
  const y = horizontal ? 0 : Math.sign(dy) * (height / 2 + 3)
  const sx = a.x + width / 2 + x
  const sy = a.y + height / 2 + y
  const tx = b.x + width / 2 - x
  const ty = b.y + height / 2 - y
  // A direct link across two levels (A → C alongside A → B → C)
  // must stay visible even when all three roles share a row.
  if (Math.abs(dx) >= column * 2 - 8) {
    const top = Math.min(...positions.map(p => p.y)) - 16
    const lane = top > 0 ? top : Math.max(...positions.map(p => p.y)) + height + 16
    const bend = Math.sign(dx) * 36
    return `M${sx} ${sy} C${sx + bend} ${sy} ${sx + bend} ${lane} ${sx + 2 * bend} ${lane}
      H${tx - 2 * bend} C${tx - bend} ${lane} ${tx - bend} ${ty} ${tx} ${ty}`
  }
  const mx = (sx + tx) / 2
  const my = (sy + ty) / 2
  const controls = horizontal ? `${mx} ${sy} ${mx} ${ty}` : `${sx} ${my} ${tx} ${my}`
  return `M${sx} ${sy} C${controls} ${tx} ${ty}`
}

export default function RoleGraph({ draft, selected, onSelect, onChange, disabled }: Props) {
  const { root_role, roles, delegations, limits, layout } = draft
  const all = [root_role, ...roles]
  const current = all.find(r => r.id === selected) ?? root_role
  const outgoing = delegations.filter(e => e.from === current.id)
  const marker = useId().replace(/:/g, '')
  const viewport = useRef<HTMLDivElement>(null)
  const [size, setSize] = useState({ x: 0, y: 0 })
  const drag = useRef<{ id: string; pointer: number; dx: number; dy: number } | null>(null)
  const [move, setMove] = useState<{ id: string; point: Point } | null>(null)
  const points = arrange(all, delegations, size, layout)
  const activePoint = points.get(current.id)!
  if (move) points.set(move.id, move.point)
  const positions = [...points.values()]

  useLayoutEffect(() => {
    const el = viewport.current!
    const observer = new ResizeObserver(() => setSize({ x: el.clientWidth, y: el.clientHeight }))
    observer.observe(el)
    return () => observer.disconnect()
  }, [])

  useLayoutEffect(() => {
    const el = viewport.current!
    const card = el.querySelector<HTMLElement>('[aria-pressed="true"]')
    if (!card) return
    if (card.offsetLeft < el.scrollLeft || card.offsetLeft + width > el.scrollLeft + el.clientWidth) {
      el.scrollLeft = card.offsetLeft - (el.clientWidth - width) / 2
    }
    if (card.offsetTop < el.scrollTop || card.offsetTop + height > el.scrollTop + el.clientHeight) {
      el.scrollTop = card.offsetTop - (el.clientHeight - height) / 2
    }
  }, [selected, size, activePoint.x, activePoint.y])

  function unavailable(to: string) {
    if (current.app_id) return '引用角色不能发起委派'
    if (outgoing.some(e => e.to === to)) return '已委派'
    if (outgoing.length >= limits.max_children) return '已达委派上限'
    const depths = levels(all, [...delegations, { from: current.id, to }])
    if (!depths) return '会形成循环'
    if (Math.max(...depths.values()) > limits.max_depth) return '超过深度上限'
    return ''
  }

  function reposition(id: string, point: Point) {
    if (disabled) return
    onChange({ ...draft, layout: { ...layout, [id]: point } })
  }

  function startDrag(event: PointerEvent<HTMLButtonElement>, id: string, p: Point) {
    if (disabled || !event.isPrimary || event.button !== 0) return
    event.currentTarget.setPointerCapture(event.pointerId)
    drag.current = { id, pointer: event.pointerId, dx: event.clientX - p.x, dy: event.clientY - p.y }
  }

  const targets = roles.filter(r => r.id !== current.id)
  return (
    <section className="role-graph" aria-label="委派关系">
      <header>
        <GitFork size={16} aria-hidden />委派关系
        <button type="button" disabled={disabled} onClick={() => {
          onChange({ ...draft, layout: Object.fromEntries(arrange(all, delegations, size, {})) })
        }}><Network size={15} aria-hidden />自动布局</button>
      </header>
      <div className="rg-viewport" ref={viewport}>
        <div className="rg-board" style={{
          width: Math.max(...positions.map(p => p.x)) + width + pad,
          height: Math.max(...positions.map(p => p.y)) + height + pad,
        }}>
          <svg className="rg-links" width="100%" height="100%" aria-hidden>
            <defs>
              {['active', 'idle'].map(tone => (
                <marker key={tone} id={marker + tone} markerWidth="6" markerHeight="6" refX="5.5" refY="3" orient="auto">
                  <path d="M0 0 L6 3 L0 6Z" fill={tone === 'active' ? 'var(--color-accent)' : 'var(--color-text-muted)'} />
                </marker>
              ))}
            </defs>
            {delegations.map(({ from, to }) => {
              const a = points.get(from)
              const b = points.get(to)
              const active = from === current.id || to === current.id
              return a && b && <path key={from + ':' + to} d={curve(a, b, positions)} fill="none" strokeWidth={1.8}
                opacity={active ? 1 : 0.65} stroke={active ? 'var(--color-accent)' : 'var(--color-text-muted)'}
                markerEnd={`url(#${marker}${active ? 'active' : 'idle'})`} />
            })}
          </svg>
          {all.map(role => {
            const { id } = role
            const p = points.get(id)!
            const root = id === root_role.id
            const Icon = role.app_id ? Link2 : root ? Bot : UserRound
            const missing = !root && !delegations.some(e => e.to === id)
            const description = role.app_id
              ? `已发布 · ${role.follow_latest ? '跟随最新' : '固定版本'}`
              : root ? '主角色' : role.required ? '必需角色' : '可选角色'
            return (
              <button type="button" key={id} aria-pressed={id === current.id} className="rg-role" disabled={disabled}
                title={role.name + ' · 拖动或使用方向键调整位置'} style={{ left: p.x, top: p.y, width, height }}
                onClick={() => onSelect(id)}
                onPointerDown={e => startDrag(e, id, p)}
                onPointerMove={e => {
                  const d = drag.current
                  if (d?.pointer !== e.pointerId) return
                  const x = Math.max(0, Math.round(e.clientX - d.dx))
                  const y = Math.max(0, Math.round(e.clientY - d.dy))
                  if (move || Math.hypot(x - p.x, y - p.y) > 3) setMove({ id, point: { x, y } })
                }}
                onPointerUp={e => {
                  if (drag.current?.pointer === e.pointerId && move?.id === id) reposition(id, move.point)
                }}
                onLostPointerCapture={() => { drag.current = null; setMove(null) }}
                onKeyDown={e => {
                  const delta: Record<string, number[]> = { ArrowLeft: [-16, 0], ArrowRight: [16, 0], ArrowUp: [0, -16], ArrowDown: [0, 16] }
                  if (!delta[e.key]) return
                  e.preventDefault()
                  const [dx, dy] = delta[e.key]
                  reposition(id, { x: Math.max(0, p.x + dx), y: Math.max(0, p.y + dy) })
                }}>
                <span className="rg-icon"><Icon size={19} aria-hidden /></span>
                <span><strong>{role.name || '未命名角色'}</strong>
                  <small className={missing ? 'rg-missing' : ''}>{missing ? '未连接' : description}</small>
                </span>
              </button>
            )
          })}
        </div>
      </div>
      <footer>
        <strong title={current.name}>{current.name || '未命名角色'}</strong>
        {current.app_id ? <span>引用角色不能发起委派</span> : (
          <>
            <ArrowRight size={15} aria-hidden />
            <Select aria-label="添加委派" disabled={disabled || !targets.length} value=""
              placeholder={targets.length ? '委派给…' : '暂无可委派角色'}
              options={targets.map(({ id, name }) => {
                const reason = unavailable(id)
                return { value: id, label: (name || id) + (reason ? `（${reason}）` : ''), disabled: !!reason }
              })}
              onChange={to => {
                if (to && !unavailable(to)) onChange({ ...draft, delegations: [...delegations, { from: current.id, to }] })
              }}
            />
          </>
        )}
        {outgoing.length > 0 && <div className="rg-targets">
          {outgoing.map(edge => {
            const name = roles.find(r => r.id === edge.to)?.name || edge.to
            return <button type="button" key={edge.to} disabled={disabled} aria-label={`移除对${name}的委派`}
              title={`移除对${name}的委派`} onClick={() => onChange({ ...draft, delegations: delegations.filter(e => e !== edge) })}>
              <span>{name}</span><X size={13} aria-hidden />
            </button>
          })}
        </div>}
      </footer>
    </section>
  )
}
