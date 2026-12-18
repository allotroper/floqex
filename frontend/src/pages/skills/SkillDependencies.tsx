import { useEffect, useState } from 'react'
import { ChevronRight, Plug, X } from 'lucide-react'
import { connectionLabel, mcpApi, policyLabels, toolAvailable, type Connection } from '@/api/mcp'
import Select from '@/components/Select'

interface Props {
  workspaceId: string
  ids: string[]
  previous?: string[]
  onChange?: (ids: string[]) => void
}

export default function SkillDependencies(props: Props) {
  const { ids, previous, onChange } = props
  const [expanded, setExpanded] = useState(ids.length > 0 || !onChange)
  const removed = (previous ?? []).filter(id => !ids.includes(id))
  if (!onChange && !ids.length && !removed.length) return null
  return <details className="skill-file" open={expanded} onToggle={e => setExpanded(e.currentTarget.open)}>
    <summary><ChevronRight size={14} /><Plug size={14} />必需的 MCP 工具
      <small>{onChange && !ids.length ? '可选' : ids.length + ' 个'}</small>
    </summary>
    {expanded && <Tools {...props} removed={removed} />}
  </details>
}

function Tools({ workspaceId, ids, previous, removed, onChange }: Props & { removed: string[] }) {
  const [connections, setConnections] = useState<Connection[]>()
  const [failed, setFailed] = useState(false)
  const [retry, setRetry] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setFailed(false)
    mcpApi(workspaceId).catalog(controller.signal).then(data => {
      if (!controller.signal.aborted) setConnections(data.connections)
    }).catch(() => { if (!controller.signal.aborted) setFailed(true) })
    return () => controller.abort()
  }, [workspaceId, retry])

  const tools = (connections ?? []).flatMap(service => service.tools.map(tool => ({
    id: tool.id, name: connectionLabel(service) + ' · ' + tool.name, policy: policyLabels[tool.policy],
    enabled: toolAvailable(service, tool),
  })))
  const choices = tools.filter(tool => tool.enabled && !ids.includes(tool.id))
  const full = ids.length >= 16
  return <div className="skill-tools">
    <small>声明依赖不会自动授权。使用此技能的角色需先绑定所选工具，工作流仅支持无工具依赖的技能。</small>
    {failed ? <div role="alert">无法加载 MCP 工具 <button type="button" className="btn btn-secondary"
      onClick={() => setRetry(n => n + 1)}>重试</button></div> :
      onChange && <Select aria-label="添加必需的 MCP 工具" value="" disabled={full || !choices.length}
        placeholder={!connections ? '加载中…' : full ? '已达 16 个工具上限' : choices.length ? '添加工具依赖' : '暂无可添加的工具'}
        options={choices.map(tool => ({ label: tool.name, value: tool.id }))}
        onChange={id => { if (!full && choices.some(tool => tool.id === id)) onChange([...ids, id]) }} />}
    {[...ids, ...removed].map(id => {
      const tool = tools.find(row => row.id === id)
      const name = tool?.name ?? '工具 ' + id
      const deleted = removed.includes(id)
      return <div className="skill-tool-row" key={id}>
        {deleted ? <del>{name} · 已移除</del> : <>
          <span>{previous && !previous.includes(id) && <b>新增 </b>}{name}</span>
          {connections && (tool?.enabled ? <small>{tool.policy}</small> : <small role="alert">不可用</small>)}
          {onChange && <button type="button" aria-label={'移除依赖 ' + name}
            onClick={() => onChange(ids.filter(key => id !== key))}><X size={15} /></button>}
        </>}
      </div>
    })}
  </div>
}
