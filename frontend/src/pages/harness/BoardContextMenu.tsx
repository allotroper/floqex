import type { KeyboardEvent } from 'react'
import CanvasContextMenu, { type CanvasMenuAnchor } from '@/components/CanvasContextMenu'
import { Bot, LockKeyhole, Trash2, Workflow } from 'lucide-react'
import type { Point } from './graphLayout'

export type MenuTarget = CanvasMenuAnchor & {
  point: Point
  node?: { key: string; name: string; removable: boolean }
}

export function isDeleteKey(e: KeyboardEvent) {
  return (e.key === 'Backspace' || e.key === 'Delete') && e.currentTarget === e.target
    && !e.defaultPrevented && !e.repeat && !e.nativeEvent.isComposing
    && !e.ctrlKey && !e.altKey && !e.metaKey && !e.shiftKey
}

export default function BoardContextMenu({ target, full, add, remove, close }: {
  target: MenuTarget
  full: boolean
  add: (type: 'role' | 'workflow', at: Point) => void
  remove: (key: string) => void
  close: () => void
}) {
  const { node, point, origin } = target
  return <CanvasContextMenu anchor={target} className="rg-context" label={node ? '节点操作' : '添加节点'} close={close}>
    <div className="rg-context-title" title={node?.name}>{node?.name ?? '添加节点'}</div>
    {node ? node.removable
      ? <button type="button" role="menuitem" className="rg-context-delete" onClick={() => { close(); origin.focus({ preventScroll: true }); remove(node.key) }}>
        <Trash2 size={16} aria-hidden />删除节点<kbd aria-hidden>⌫</kbd>
      </button>
      : <button type="button" role="menuitem" disabled><LockKeyhole size={16} aria-hidden />固定节点，无法删除</button>
      : <>
        <button type="button" role="menuitem" disabled={full} onClick={() => add('role', point)}>
          <Bot size={17} aria-hidden />添加角色{full && <small>已达上限</small>}
        </button>
        <button type="button" role="menuitem" onClick={() => add('workflow', point)}>
          <Workflow size={17} aria-hidden />添加工作流
        </button>
      </>}
  </CanvasContextMenu>
}
