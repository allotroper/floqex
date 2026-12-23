import { useEffect, useMemo, useState } from 'react'
import { Link } from 'react-router-dom'
import { ExternalLink, RefreshCw, X } from 'lucide-react'
import { connectionLabel, mcpApi, policyLabels, toolAvailable, toolBindingKey, type Connection, type ToolBinding } from '@/api/mcp'
import Select from '@/components/Select'

export function indexTools(connections: Connection[]) {
  return new Map(connections.flatMap(service => service.tools.map(tool => {
    const binding = { connection_id: service.id, tool_id: tool.id }
    const key = toolBindingKey(binding)
    return [key, { service, tool, binding, key, available: toolAvailable(service, tool) }] as const
  })))
}

export function bindingIssue(tools: ReturnType<typeof indexTools> | undefined, binding: ToolBinding) {
  if (!tools) return
  const item = tools.get(toolBindingKey(binding))
  if (!item) return '当前目录中找不到此工具。请检查服务和工具状态。若工具 ID 已变更，请移除此项，重新添加工具并发布智能体。'
  if (!item.service.enabled) return '服务已停用，请先启用该服务。'
  if (!item.tool.enabled) return '工具已停用，请在 MCP 工具中启用并检查调用策略。'
  if (item.tool.policy === 'deny') return '当前策略禁止调用，请在 MCP 工具中调整调用策略。'
}

// Share one catalog across roles, even when their settings are collapsed.
export function useMcpCatalog(workspace: string, enabled: boolean, reload: number) {
  const [connections, setConnections] = useState<Connection[]>()
  const [failed, setFailed] = useState(false)
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    setConnections(undefined)
    setFailed(false)
    if (!enabled) return
    const controller = new AbortController()
    mcpApi(workspace).catalog(controller.signal).then(data => {
      if (!controller.signal.aborted) setConnections(data.connections)
    }).catch(() => { if (!controller.signal.aborted) setFailed(true) })
    const onVisible = () => { if (!document.hidden) setRevision(n => n + 1) }
    document.addEventListener('visibilitychange', onVisible)
    return () => {
      controller.abort()
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [workspace, enabled, revision, reload])
  const tools = useMemo(() => connections && indexTools(connections), [connections])
  return { tools, failed, refresh: () => setRevision(n => n + 1) }
}

export default function McpBindings({ catalog, value, onChange }: {
  catalog: ReturnType<typeof useMcpCatalog>
  value: ToolBinding[]
  onChange: (bindings: ToolBinding[]) => void
}) {
  const { tools, failed, refresh } = catalog
  const selected = new Set(value.map(toolBindingKey))
  const choices = tools ? Array.from(tools.values()).filter(({ available, key }) => available && !selected.has(key)) : []
  const full = value.length >= 16
  return <div className="he-mcp">
    <div className="he-mcp-picker">
      <Select aria-label="添加 MCP 工具" value="" disabled={!choices.length || full}
        placeholder={failed ? '加载失败' : !tools ? '加载中…' : full ? '每个角色最多 16 个工具' : choices.length ? '添加工具' : '暂无可添加的工具'}
        options={choices.map(({ key, service, tool }) => ({ value: key, label: tool.name, group: connectionLabel(service) }))}
        onChange={key => {
          const item = choices.find(row => row.key === key)
          if (item && !full) onChange([...value, item.binding])
        }} />
      <button className="btn btn-secondary" type="button" title="刷新 MCP 工具列表" aria-label="刷新 MCP 工具列表"
        disabled={!tools && !failed} onClick={refresh}><RefreshCw size={14} /></button>
    </div>
    {failed && <span role="alert">无法加载工具，请刷新重试。</span>}
    {value.map((binding, i) => {
      const key = toolBindingKey(binding)
      const item = tools?.get(key)
      const issue = bindingIssue(tools, binding)
      const { service, tool } = item ?? {}
      const name = tool?.name ?? '工具 ' + binding.tool_id
      return <div className="he-mcp-item" key={key}>
        <div><strong>{name}</strong>
          <button className="he-icon" type="button" aria-label={'移除工具 ' + name}
            onClick={() => onChange(value.filter((_, index) => index !== i))}><X size={14} /></button>
        </div>
        {service && tool && <small>{connectionLabel(service)} · {policyLabels[tool.policy]} · {tool.effect === 'read' ? '只读' : '写入'}</small>}
        {issue && <small role="alert" tabIndex={-1}>{issue}</small>}
      </div>
    })}
    <small>调用时自动使用工具的最新策略。个人凭据由任务发起人配置。</small>
    <Link to="/mcp" target="_blank" rel="noopener noreferrer">管理 MCP 工具 <ExternalLink size={12} /></Link>
  </div>
}
