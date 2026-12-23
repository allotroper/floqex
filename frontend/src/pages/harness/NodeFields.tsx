import { Dices, LockKeyhole } from 'lucide-react'
import type { HarnessDraft, Role, WorkflowBinding } from '@/api/harness'
import { bindingKey, graphNodes, roleKey } from './graphLayout'

type Node = Role | WorkflowBinding
const reserved = new Map([['start', '开始节点'], ['end', '结束节点'], ['root', '主智能体']])

// Use exactly the nodes on the canvas. In particular, a manual shortcut and
// its source card are one node, while a copied binding is a separate node.
export function nodeIDs(draft: HarnessDraft) {
  const nodes = graphNodes(draft)
  const owners = new Map<string, Map<string, string>>()
  for (const { key, role, binding } of nodes) {
    const node = role ?? binding
    if (!node) continue
    const id = node.node_id || node.id
    const group = owners.get(id) ?? new Map<string, string>()
    group.set(key, node.name || node.id)
    owners.set(id, group)
  }
  function error(node: Node) {
    const role = 'prompt' in node
    if (role && node.id === 'root') return ''
    const id = node.node_id || node.id
    if (!/^[a-zA-Z0-9_-]{1,64}$/.test(id)) return '请输入 1–64 位英文字母、数字、下划线或短横线。'
    if (reserved.has(id)) return `${id} 仅供${reserved.get(id)}使用。`
    const key = role ? roleKey(node.id) : bindingKey(node.id)
    for (const [other, label] of owners.get(id) ?? []) {
      if (other !== key) return `此 ID 已被「${label}」使用。`
    }
    return ''
  }
  function nextRoleNumber() {
    const used = new Set(draft.roles.map(r => r.id))
    let number = 1
    while (used.has(`role_${number}`) || owners.has(`role_${number}`)) number++
    return number
  }
  function generate(node: Node) {
    let id: string
    do {
      const bytes = crypto.getRandomValues(new Uint8Array(4))
      id = 'node_' + Array.from(bytes, b => b.toString(16).padStart(2, '0')).join('')
    } while (owners.has(id) || id === node.node_id || id === node.id)
    return id
  }
  return { nodes, error, nextRoleNumber, generate }
}

export default function NodeFields({ node, draft, onChange, placeholder }: {
  node: Node
  draft: HarnessDraft
  onChange: (patch: { name?: string; node_id?: string }) => void
  placeholder?: string
}) {
  const role = 'prompt' in node
  const locked = role && node.id === 'root'
  const value = locked ? node.node_id || node.id : node.node_id ?? node.id
  const ids = nodeIDs(draft)
  const error = ids.error(node)
  const lock = locked && <LockKeyhole size={14} aria-hidden />
  const note = '在广场和 API 的过程数据中用 node_id 筛选此节点。'
  return <div className="he-identity">
    <div className="he-identity-fields" data-locked={locked}>
      <div>
        <label htmlFor="he-node-name">{role ? '角色名称' : '显示名称'}</label>
        <input id="he-node-name" type="text" autoComplete="off" value={node.name ?? ''} maxLength={128}
          placeholder={placeholder ?? '输入角色名称'} readOnly={locked}
          onChange={locked ? undefined : e => onChange({ name: e.target.value })} />
        {lock}
      </div>
      <div>
        <label htmlFor="he-node-id" title={note}>节点 ID</label>
        <input id="he-node-id" type="text" maxLength={64} autoComplete="off" spellCheck={false} autoCapitalize="none"
          value={value} title={value || undefined} readOnly={locked}
          aria-invalid={!!error} aria-describedby="he-node-id-note"
          onChange={locked ? undefined : e => onChange({ node_id: e.target.value })} />
        {lock || <button type="button" aria-label="生成节点 ID" title="生成节点 ID"
          onClick={() => onChange({ node_id: ids.generate(node) })}><Dices size={16} aria-hidden /></button>}
      </div>
    </div>
    <small id="he-node-id-note" aria-live="polite" data-error={!!error}>
      {error || (locked ? '主智能体的名称和节点 ID 已锁定。' : note)}
    </small>
  </div>
}
