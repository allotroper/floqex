import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { ExternalLink, RefreshCw, X } from 'lucide-react'
import { connectionLabel, mcpApi, policyLabels, toolAvailable, type Connection, type ToolBinding } from '@/api/mcp'
import Checkbox from '@/components/Checkbox'
import Select from '@/components/Select'

export default function McpBindings({ workspace, value, onChange }: {
  workspace: string
  value: ToolBinding[]
  onChange: (bindings: ToolBinding[]) => void
}) {
  const [connections, setConnections] = useState<Connection[]>()
  const [failed, setFailed] = useState(false)
  const [refresh, setRefresh] = useState(0)
  useEffect(() => {
    const controller = new AbortController()
    setConnections(undefined)
    setFailed(false)
    mcpApi(workspace).catalog(controller.signal).then(data => {
      if (!controller.signal.aborted) setConnections(data.connections)
    }).catch(() => { if (!controller.signal.aborted) setFailed(true) })
    return () => controller.abort()
  }, [workspace, refresh])

  const tools = (connections ?? []).flatMap(service => service.tools.map(tool => ({
    service, tool, available: toolAvailable(service, tool),
  })))
  const choices = tools.filter(({ available, service, tool }) => available &&
    !value.some(row => row.connection_id === service.id && row.tool_id === tool.id))
  const full = value.length >= 16
  return <div className="he-mcp">
    <div className="he-mcp-picker">
      <Select aria-label="添加 MCP 工具" value="" disabled={!choices.length || full}
        placeholder={failed ? '加载失败' : !connections ? '加载中…' : full ? '每个角色最多 16 个工具' : choices.length ? '添加工具' : '暂无可添加的工具'}
        options={choices.map(({ service, tool }) => ({ value: tool.id, label: tool.name, group: connectionLabel(service) }))}
        onChange={id => {
          const item = choices.find(row => row.tool.id === id)
          if (!item || full) return
          const { service, tool } = item
          onChange([...value, { connection_id: service.id, tool_id: tool.id, tool_version_id: tool.version_id }])
        }} />
      <button className="btn btn-secondary" type="button" title="刷新 MCP 工具列表" aria-label="刷新 MCP 工具列表"
        disabled={!connections && !failed} onClick={() => setRefresh(n => n + 1)}><RefreshCw size={14} /></button>
    </div>
    {failed && <span role="alert">无法加载工具，请刷新重试。</span>}
    {value.map((binding, i) => {
      const item = tools.find(({ service, tool }) => service.id === binding.connection_id && tool.id === binding.tool_id)
      const { service, tool } = item ?? {}
      const name = tool?.name ?? '工具 ' + binding.tool_id
      const replace = (follow: boolean) => {
        if (!tool || !item?.available) return
        onChange(value.map((row, index) => index === i
          ? { ...row, follow_latest: follow, tool_version_id: follow ? '' : tool.version_id } : row))
      }
      return <div className="he-mcp-item" key={binding.connection_id + ':' + binding.tool_id}>
        <div><strong>{name}</strong>
          <button className="he-icon" type="button" aria-label={'移除工具 ' + name}
            onClick={() => onChange(value.filter((_, index) => index !== i))}><X size={14} /></button>
        </div>
        {service && tool && <small>{connectionLabel(service)} · {policyLabels[tool.policy]} · {tool.effect === 'read' ? '只读' : '写入'}</small>}
        {connections && !item?.available && <small role="alert">当前工具不可用，请检查服务或更换绑定。</small>}
        <Checkbox label="跟随最新版本" checked={!!binding.follow_latest} disabled={!item?.available} onChange={replace} />
        {!binding.follow_latest && <small>已固定版本 {binding.tool_version_id}</small>}
        {!binding.follow_latest && item?.available && tool?.version_id !== binding.tool_version_id &&
          <small role="alert">旧版本已失效，请核对最新策略。
            <button type="button" className="he-link" onClick={() => replace(false)}>更新到最新版本</button>
          </small>}
      </div>
    })}
    <small>默认固定工具版本。个人凭据由任务发起人配置。</small>
    <Link to="/mcp" target="_blank" rel="noopener noreferrer">管理 MCP 工具 <ExternalLink size={12} /></Link>
  </div>
}
