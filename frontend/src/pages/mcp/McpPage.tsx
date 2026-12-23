import { useEffect, useRef, useState } from 'react'
import { Link, NavLink } from 'react-router-dom'
import { ChevronDown, ClipboardCheck, KeyRound, Pencil, Plug, Plus, Power, RefreshCw, Server, Settings2, Unplug, Wrench } from 'lucide-react'
import { useAuth } from '@/contexts/AuthContext'
import { useWorkspace } from '@/contexts/WorkspaceContext'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import { authLabels, mcpApi, policyLabels, toolAvailable, type Catalog, type Connection, type McpTool, type SyncPreview } from '@/api/mcp'
import ConfirmDialog from '@/components/ConfirmDialog'
import { showToast } from '@/utils/toast'
import ConnectionDialog, { type Edit } from './ConnectionDialog'
import { ApprovalList } from './Approval'
import '../resources.css'
import '../management.css'
import './mcp.css'

export default function McpPage({ approvals = false }: { approvals?: boolean }) {
  const { currentId, workspaces } = useWorkspace()
  const { user } = useAuth()
  const workspace = workspaces.find(row => row.id === currentId)
  if (!workspace || !user) return <div className="page resource-list">
    <div className="resource-empty"><Plug size={28} /><h2>请先选择工作空间</h2>
      <Link to={workspaces.length ? '/dashboard' : '/workspace'}>{workspaces.length ? '选择工作空间' : '加入工作空间'}</Link>
    </div>
  </div>
  return <WorkspaceTools key={user.id + ':' + workspace.id + ':' + approvals} workspace={workspace.id} approvals={approvals} />
}

function WorkspaceTools({ workspace, approvals }: { workspace: string; approvals: boolean }) {
  const [catalog, setCatalog] = useState<Catalog>()
  const [error, setError] = useState('')
  const [query, setQuery] = useState('')
  const [edit, setEdit] = useState<Edit>()
  const [confirmToggle, setConfirmToggle] = useState<{ row: Connection; tool: McpTool }>()
  const [busy, setBusy] = useState(false)
  const [refresh, setRefresh] = useState(0)
  const locked = useRef(false)
  const mounted = useRef(false)
  const client = mcpApi(workspace)
  const canManage = catalog?.can_manage === true

  useEffect(() => {
    if (approvals) return
    mounted.current = true
    const controller = new AbortController()
    mcpApi(workspace).catalog(controller.signal).then(data => {
      if (!controller.signal.aborted) setCatalog(data)
    }).catch(e => {
      if (!controller.signal.aborted) setError(getApiErrorMessage(e, '加载服务失败，请重试'))
    })
    return () => {
      mounted.current = false
      controller.abort()
    }
  }, [workspace, refresh, approvals])

  function reload() {
    setCatalog(undefined)
    setError('')
    setEdit(undefined)
    setRefresh(n => n + 1)
  }

  function open(next?: Edit) {
    if (busy) return
    setEdit(next)
    setError('')
  }

  async function perform(action: () => Promise<Connection | number | SyncPreview>, service?: Connection,
    operation?: 'enableAdded' | 'toggle') {
    if (locked.current || !catalog) return
    locked.current = true
    setBusy(true)
    setError('')
    try {
      const result = await action()
      if (!mounted.current) return
      if (typeof result === 'number' && Number.isSafeInteger(result) && result >= 0) {
        showToast('连接成功，发现 ' + result + ' 个工具', 'success')
        return
      }
      if (typeof result === 'object' && 'preview_id' in result) {
        if (service) setEdit({ kind: 'sync', service, preview: result })
        return
      }
      const expected = service && service.revision + (edit?.kind === 'credential' ? 0 : 1)
      if (typeof result !== 'object' || (service && (result.id !== service.id || result.revision !== expected))) {
        throw new Error('响应与当前服务不一致，请刷新确认')
      }
      const rest = catalog.connections.filter(c => c.id !== result.id)
      const connections = service ? catalog.connections.map(c => c.id === result.id ? result : c) : [result, ...rest]
      setCatalog({ ...catalog, connections })
      setEdit(undefined)
      if (operation === 'toggle') return
      if (edit?.kind !== 'policy') setQuery('')
      const message = edit?.kind === 'connection' && service?.tools.length && !result.tools.length
        ? '服务已保存，原工具绑定已失效。请同步并启用工具，在编排中重新绑定并发布。'
        : operation === 'enableAdded' && edit?.kind === 'sync' ? '已同步并启用 ' + edit.preview.added.length + ' 个新增工具'
        : edit?.kind === 'sync' ? '已同步 ' + result.tools.length + ' 个工具，请核对调用策略' : '已保存'
      showToast(message, 'success')
    } catch (e) {
      if (!mounted.current) return
      const status = harnessFailure(e)
      if ([403, 404, 409].includes(status) || (!status && (edit || operation === 'toggle'))) {
        reload()
        showToast(status === 409 ? '服务或工具定义已变更，请刷新核对后再操作' :
          status ? '服务或权限已变更，请检查访问权限' : '未收到保存确认，已重新获取服务列表，请核对后再操作', 'error')
      } else setError(getApiErrorMessage(e, '请求未完成，请重试'))
    } finally {
      locked.current = false
      if (mounted.current) {
        setBusy(false)
        setConfirmToggle(undefined)
      }
    }
  }

  function toggleTool(row: Connection, tool: McpTool, confirmed = false) {
    if (!canManage || row.scope !== 'workspace' || locked.current) return
    if (!confirmed && (toolAvailable(row, tool) || (!tool.enabled && tool.policy === 'auto' && tool.effect === 'write'))) {
      setConfirmToggle({ row, tool })
      return
    }
    void perform(() => client.configure(row, tool.id, { enabled: !tool.enabled }), row, 'toggle')
  }

  const needle = query.trim().toLowerCase()
  const match = (s: string) => s.toLowerCase().includes(needle)
  const services = (catalog?.connections ?? []).map(row => ({
    row,
    tools: match(row.name) ? row.tools : row.tools.filter(tool => match(tool.name) || match(tool.description ?? '')),
  })).filter(({ row, tools }) => match(row.name) || tools.length)
  return <div className="page resource-list management-page mcp-page">
    <header className="resource-header">
      <h1>MCP 工具</h1>
      {canManage && <button type="button" className="btn btn-primary" disabled={busy}
        onClick={() => open({ kind: 'connection' })}><Plus size={16} />添加服务</button>}
      <p>查看智能体可调用的工具和审批方式，管理你的个人凭据。</p>
    </header>
    <nav className="mcp-nav" aria-label="MCP 工具">
      <NavLink to="/mcp" end><Server size={16} />服务与工具</NavLink>
      <NavLink to="/mcp/approvals"><ClipboardCheck size={16} />待我审批</NavLink>
    </nav>
    {approvals ? <ApprovalList workspace={workspace} /> : <>
      {error && !edit && <div role="alert" className="mcp-error">{error}
        <button className="btn btn-secondary" disabled={busy} onClick={reload}>重新加载</button>
      </div>}
      {!catalog && !error && <p role="status">加载服务中…</p>}
      {catalog && !catalog.connections.length && <div className="resource-empty">
        <span className="resource-icon"><Unplug size={28} /></span><h2>还没有 MCP 服务</h2>
        <p>{canManage ? '添加服务后，测试连接并同步可用工具。' : '平台或工作空间管理员启用工具后，可在这里查看。'}</p>
        <button type="button" className="btn btn-secondary" onClick={reload} disabled={busy}><RefreshCw size={15} />刷新服务列表</button>
      </div>}
      {!!catalog?.connections.length && <>
        <div className="mcp-bar">
          <strong>{catalog.connections.length} 个服务</strong>
          <input type="search" aria-label="搜索服务或工具" placeholder="搜索服务或工具" value={query} onChange={e => setQuery(e.target.value)} />
          <button className="btn btn-secondary" type="button" title="刷新服务列表" aria-label="刷新服务列表" onClick={reload} disabled={busy}>
            <RefreshCw size={15} />
          </button>
        </div>
        {!services.length && <p role="status">没有匹配的服务或工具</p>}
      </>}
      {services.map(({ row, tools }) => {
        const builtin = row.scope === 'builtin'
        const editable = canManage && !builtin
        const personal = row.auth_mode === 'personal'
        const ready = row.enabled && (!personal || row.credential_configured)
        return <article key={row.id} className="mcp-card">
          <header>
            <span className="resource-icon"><Plug size={21} aria-hidden /></span>
            <div className="mcp-heading">
              <h2>{row.name}<span className="mcp-state" data-active={row.enabled}>{row.enabled ? '已启用' : '已停用'}</span></h2>
              <p>{builtin ? '系统提供 · 由平台管理员维护' : row.endpoint}</p>
            </div>
            {editable && <button className="btn btn-secondary" disabled={busy} type="button"
              onClick={() => open({ kind: 'connection', service: row })}><Pencil size={14} />编辑</button>}
          </header>
          <div className="mcp-bar mcp-access">
            <span><KeyRound size={15} />{personal ? '个人凭据' : '服务账号'}
              {' · ' + authLabels[row.auth_type]}
              {(personal || editable) && row.auth_type !== 'none' && (row.credential_configured ? ' · 已设置' : ' · 未设置')}
            </span>
            <div className="mcp-buttons">
              {personal && <button type="button" disabled={busy} className="btn btn-secondary"
                onClick={() => open({ kind: 'credential', service: row })}>我的凭据</button>}
              {!builtin && (canManage || personal) && <button type="button" disabled={busy || !ready} className="btn btn-secondary"
                onClick={() => void perform(() => client.test(row), row)}>测试连接</button>}
              {editable && <button type="button" disabled={busy || !ready} className="btn btn-secondary"
                onClick={() => void perform(() => client.preview(row), row)}><RefreshCw size={13} />同步工具</button>}
            </div>
          </div>
          {!tools.length ? <p className="mcp-empty">{editable ? '暂无工具。启用服务并同步后，可逐项配置策略。' : '暂时没有可用工具。'}</p> :
            <div className="mcp-tools">{tools.map(tool => <div key={tool.id} className="mcp-tool">
              <Wrench size={16} aria-hidden />
              <details>
                <summary>{tool.name}<ChevronDown size={14} aria-hidden /></summary>
                <p>{tool.description || '暂无描述'}</p>
                <small>输入参数</small>
                <pre>{JSON.stringify(tool.input_schema, null, 2)}</pre>
              </details>
              <span className="mcp-effect">{tool.effect === 'read' ? '只读' : '写入'}</span>
              <span className="mcp-state" role="status" aria-label={tool.name} data-active={tool.enabled && tool.policy !== 'deny'}>
                {tool.enabled ? policyLabels[tool.policy] : '未启用'}
              </span>
              {editable && <div className="mcp-buttons mcp-tool-actions">
                <button type="button" className="btn btn-secondary" disabled={busy} data-enable={!tool.enabled}
                  aria-label={(tool.enabled ? '停用 ' : '启用 ') + tool.name}
                  title={!tool.enabled && tool.policy === 'deny' ? '启用后仍禁止调用，请在「设置策略」中调整。' : '调用策略 · ' + policyLabels[tool.policy]}
                  onClick={() => toggleTool(row, tool)}>
                  <Power size={14} aria-hidden />{tool.enabled ? '停用' : '启用'}
                </button>
                <button type="button" className="btn btn-secondary" disabled={busy}
                  onClick={() => open({ kind: 'policy', service: row, tool })}><Settings2 size={14} />设置策略</button>
              </div>}
            </div>)}</div>}
        </article>
      })}
      {edit && <ConnectionDialog workspace={workspace} edit={edit} busy={busy} error={error}
        close={() => open()} submit={(action, enableAdded) => void perform(action, edit.service, enableAdded ? 'enableAdded' : undefined)} />}
      {confirmToggle && <ConfirmDialog open title={confirmToggle.tool.enabled ? '停用 MCP 工具？' : '启用自动写入工具？'}
        confirmText={confirmToggle.tool.enabled ? '确认停用' : '确认启用'} loading={busy}
        description={confirmToggle.row.name + ' 的「' + confirmToggle.tool.name + '」' + (confirmToggle.tool.enabled
          ? '停用后，绑定它的智能体将无法启动，待执行的调用及审批将失效。重新启用后可继续使用原绑定。'
          : '已设为自动执行。启用后，智能体无需确认即可修改外部数据。')}
        onCancel={() => setConfirmToggle(undefined)}
        onConfirm={() => toggleTool(confirmToggle.row, confirmToggle.tool, true)} />}
    </>}
  </div>
}
