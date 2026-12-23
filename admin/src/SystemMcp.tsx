import { useCallback, useState } from 'react'
import { Plus, Plug } from 'lucide-react'
import { ApiError } from './api'
import { domainPolicyApi, effects, policies, type Connection, type DomainPolicy, type Tool } from './catalogApi'
import { CatalogDialog, CatalogList } from './Catalog'
import McpDomainPolicy from './McpDomainPolicy'
import { useResource } from './useResource'
import { CatalogPage, useCatalog } from './WorkspaceCatalog'
import Select from './Select'
import { LoadState, Message, Password, Toggle, useNotice } from './ui'

type Action =
  | { kind: 'connection'; row?: Connection }
  | { kind: 'credential' | 'test' | 'sync' | 'toggle'; row: Connection }
  | { kind: 'policy'; row: Connection; tool: Tool }
type Handlers = { close: () => void; changed: (message: string) => void }

const identities = { service: '服务账号', personal: '个人凭据' }
const options = (labels: Record<string, string>) => Object.entries(labels).map(([value, label]) => ({ value, label }))

function serviceAvailability(enabled: boolean, audience: string) {
  return enabled ? '启用后，已审核并允许调用的工具将对' + audience + '开放。' : audience + '将无法调用此服务的工具。'
}

function serviceChangeHint(enabled: boolean) {
  return enabled
    ? '已绑定的智能体将自动使用最新策略，无需重新绑定或发布。停用前的审批仍然无效。'
    : '停用后会保留已有绑定，但待执行的调用及其审批将失效。'
}

function validAddress(address: string) {
  try {
    const url = new URL(address)
    return url.protocol === 'https:' && !url.port && !/[?#@\s\\]/.test(address)
  } catch {
    return false
  }
}

function ConnectionEditor({ row, credential, changed, close }: Handlers & { row?: Connection; credential: boolean }) {
  const { mcp, scopeLabel, audience } = useCatalog()
  const [name, setName] = useState(row?.name ?? '')
  const [endpoint, setEndpoint] = useState(row?.endpoint ?? '')
  const [mode, setMode] = useState(row?.auth_mode ?? 'service')
  const [enabled, setEnabled] = useState(row?.enabled ?? true)
  const [token, setToken] = useState('')
  const [clear, setClear] = useState(false)
  const reset = !!row && (endpoint.trim() !== row.endpoint || mode !== row.auth_mode)
  const configured = row?.credential_configured && !reset
  const dirty = reset || !!token || clear || name !== (row?.name ?? '') || enabled !== (row?.enabled ?? true)
  const warning = reset ? '变更地址或调用身份将清除已有凭据和工具。' + audience + '需要重新授权。请重新同步、审核工具，并在智能体中重新绑定。'
    : credential ? clear ? '清除后，后台测试连接或同步工具前需重新设置发现凭据。' : ''
      : row && (token || clear) ? '变更服务令牌会使现有工具和绑定失效。请重新同步、审核工具，并在智能体中重新绑定。'
        : row && enabled !== row.enabled && row.tools.length
          ? serviceAvailability(enabled, audience) + serviceChangeHint(enabled) : ''

  function clearInput() {
    setToken('')
    setClear(false)
  }

  async function save() {
    if (token && !/^[!-~]{1,4096}$/.test(token)) throw new ApiError('令牌只能包含可见的英文字符、数字或符号，最多 4096 个字符。')
    if (credential && row) {
      if (!clear && !token) throw new ApiError('请输入发现令牌。')
      await mcp.credential(row, clear ? '' : token)
      changed(clear ? '发现凭据已清除' : '发现凭据已保存')
      return
    }
    if (!name.trim() || Array.from(name.trim()).length > 80) throw new ApiError('请输入 1 到 80 个字符的服务名称。')
    if (!validAddress(endpoint.trim())) throw new ApiError('请输入默认端口的 HTTPS 地址，不含凭据、查询参数或片段。')
    await mcp.save({
      name: name.trim(), endpoint: endpoint.trim(), auth_mode: mode, enabled,
      ...(mode === 'service' && (token || clear) ? { token: clear ? '' : token } : {}),
    }, row)
    changed(row ? scopeLabel + ' MCP 服务已保存' : '服务已添加，请同步并审核工具')
  }

  return <CatalogDialog title={credential ? '设置发现凭据' : (row ? '编辑' : '添加') + scopeLabel + ' MCP 服务'}
    action="保存" save={save} dirty={dirty} disabled={!dirty} warning={warning} close={close}>
    {credential ? <>
      <p className="subject">{row?.name} · {row?.endpoint}</p>
      <p>此凭据仅供当前管理员测试连接和同步工具。前台成员调用时使用各自的个人凭据。</p>
    </> : <>
      <label className="field">服务名称
        <input value={name} onChange={e => setName(e.target.value)} placeholder="例如，团队日历" />
      </label>
      <label className="field">服务地址
        <input inputMode="url" spellCheck={false} value={endpoint} onChange={e => { setEndpoint(e.target.value); clearInput() }}
          placeholder="https://example.com/mcp" />
        <small>请输入符合全局域名访问设置的公网 HTTPS 地址。</small>
      </label>
      <div className="field">调用身份
        <Select label="调用身份" options={options(identities)} value={mode} onChange={value => {
          setMode(value as Connection['auth_mode'])
          clearInput()
        }} />
        <small>{mode === 'personal' ? '保存后，请为测试和同步设置发现凭据。前台成员单独配置个人凭据。' :
          audience + '的成员通过同一个服务账号调用，请限制账号权限。'}</small>
      </div>
    </>}
    {(credential || mode === 'service') && <>
      <Password id="mcp-token" label={credential ? '发现令牌' : '服务令牌（可选）'} disabled={clear} autoComplete="new-password"
        value={token} onChange={e => setToken(e.target.value)}
        placeholder={configured ? '已设置，输入新令牌可替换' : '输入 Bearer 令牌'} />
      {configured && <Toggle title="清除已保存的凭据" hint="保存后生效" value={clear} change={value => { setToken(''); setClear(value) }} />}
    </>}
    {!credential && <Toggle title="启用服务" hint="启用后可以同步工具。请单独审核每个工具的调用策略。"
      value={enabled} change={setEnabled} />}
  </CatalogDialog>
}

function ToolEditor({ row, tool, close, changed }: Handlers & { row: Connection; tool: Tool }) {
  const { mcp, audience } = useCatalog()
  const [policy, setPolicy] = useState(tool.policy)
  const [effect, setEffect] = useState(tool.effect)
  const [enabled, setEnabled] = useState(tool.enabled)
  const dirty = policy !== tool.policy || effect !== tool.effect || enabled !== tool.enabled
  return <CatalogDialog title="审核工具" close={close} action="保存策略" dirty={dirty} disabled={!dirty}
    warning={enabled && policy === 'auto' && effect === 'write' ? '此工具可以在无需确认的情况下修改外部数据。' : ''}
    save={async () => {
      await mcp.configure(row, tool, { policy, effect, enabled })
      changed('工具策略已保存')
    }}>
    <div>
      <p className="subject">{row.name} / {tool.name}</p>
      <small>{tool.description || '服务未提供工具描述'}</small>
    </div>
    <details className="catalog-tools">
      <summary>查看输入参数定义</summary>
      <pre>{JSON.stringify(tool.input_schema, null, 2)}</pre>
    </details>
    <div className="field">操作类型
      <Select label="操作类型" value={effect} options={options(effects)} onChange={value => setEffect(value as Tool['effect'])} />
    </div>
    <div className="field">调用策略
      <Select label="调用策略" value={policy} options={options(policies)} onChange={value => setPolicy(value as Tool['policy'])} />
    </div>
    <Toggle title="启用工具" hint={policy === 'deny' ? '禁止调用的工具无法执行。' : '服务和工具同时启用后向' + audience + '开放。'}
      value={enabled} change={setEnabled} />
    <p className="hint">已绑定的智能体从下一轮模型调用起自动使用新策略，无需重新绑定或发布。按旧策略生成的待执行调用及其审批将失效。</p>
  </CatalogDialog>
}

function SyncDialog({ row, close, changed }: Handlers & { row: Connection }) {
  const { mcp, audience } = useCatalog()
  const load = useCallback((signal: AbortSignal) => mcp.preview(row, signal), [mcp, row])
  const data = useResource(load)
  const preview = data.value
  if (!preview) return <CatalogDialog title="同步工具预览" close={close}><LoadState error={data.error} retry={data.retry} /></CatalogDialog>
  const changes = preview.added.length + preview.changed.length + preview.removed.length
  return <CatalogDialog title="同步工具预览" close={close} action="确认同步" disabled={!changes}
    save={async () => {
      await mcp.sync(row, preview)
      changed('同步完成，请审核新增或变更的工具')
    }}>
    <p className="subject">{row.name} · {preview.unchanged} 个工具保持不变</p>
    {([['新增', preview.added], ['变更', preview.changed], ['移除', preview.removed]] as const).map(([label, names]) =>
      <div key={label}><strong>{label} {names.length}</strong><p>{names.join('、') || '—'}</p></div>)}
    {!!changes && <p className="hint warning">新增和变更的工具需要审核后再启用。移除的工具将在{audience}失效。</p>}
  </CatalogDialog>
}

function TestConnection({ row, close }: { row: Connection; close: () => void }) {
  const { mcp } = useCatalog()
  const load = useCallback((signal: AbortSignal) => mcp.test(row, signal), [mcp, row])
  const test = useResource(load)
  return <CatalogDialog title="测试连接" close={close}>
    <p className="subject">{row.name}</p>
    {test.value ? <Message success>连接成功，发现 {test.value.tool_count} 个工具。</Message> :
      <LoadState error={test.error} retry={test.retry} />}
  </CatalogDialog>
}

function ToggleService({ row, close, changed }: Handlers & { row: Connection }) {
  const { mcp, scopeLabel, audience } = useCatalog()
  const { name, endpoint, auth_mode, enabled } = row
  const verb = enabled ? '停用' : '启用'
  return <CatalogDialog title={verb + scopeLabel + ' MCP 服务'} close={close} danger={enabled} action={'确认' + verb}
    save={async () => {
      await mcp.save({ name, endpoint, auth_mode, enabled: !enabled }, row)
      changed('服务已' + verb)
    }}>
    <p className="subject">{name}</p>
    <p>{serviceAvailability(!enabled, audience)}</p>
    {!!row.tools.length && <p className="hint warning">{serviceChangeHint(!enabled)}</p>}
  </CatalogDialog>
}

function domainBlock(policy: DomainPolicy | undefined, endpoint: string) {
  if (policy?.mode === 'disabled') return '全局设置已禁用远程 MCP'
  if (policy?.mode === 'allowlist') {
    try {
      if (!policy.hosts.includes(new URL(endpoint).hostname)) return '服务域名不在全局白名单中'
    } catch {
      return '服务地址无效'
    }
  }
}

function ServiceRow({ row, open, policy }: { row: Connection; open: (action: Action) => void; policy?: DomainPolicy }) {
  const personal = row.auth_mode === 'personal'
  const blocked = domainBlock(policy, row.endpoint)
  const ready = row.enabled && !blocked && (!personal || row.credential_configured)
  const available = row.tools.filter(tool => row.enabled && !blocked && tool.enabled && tool.policy !== 'deny').length
  return <>
    <div className="catalog-item">
      <div className="catalog-info">
        <h2><Plug /><span>{row.name}</span>
          <span className={row.enabled ? 'badge' : 'badge off'}>{row.enabled ? '已启用' : '已停用'}</span>
        </h2>
        <small>{row.endpoint}</small>
        {blocked && <small className="domain-blocked">{blocked}</small>}
        <small>{identities[row.auth_mode]} · {personal ? '发现凭据' : '服务令牌'}{row.credential_configured ? '已设置' : '未设置'}</small>
      </div>
      <div className="actions">
        <button className="plain" onClick={() => open({ kind: 'connection', row })}>编辑</button>
        {personal && <button className="plain" onClick={() => open({ kind: 'credential', row })}>发现凭据</button>}
        <button className="plain" disabled={!ready} onClick={() => open({ kind: 'test', row })}>测试连接</button>
        <button className="plain accent" disabled={!ready} onClick={() => open({ kind: 'sync', row })}>同步工具</button>
        <button className={row.enabled ? 'plain negative' : 'plain'} onClick={() => open({ kind: 'toggle', row })}>
          {row.enabled ? '停用' : '启用'}
        </button>
      </div>
    </div>
    {row.tools.length ? <details className="catalog-tools">
      <summary>工具清单 · {policy ? `前台可用 ${available} / ${row.tools.length}` : `共 ${row.tools.length} 项`}</summary>
      {row.tools.map(tool => <div className="catalog-item" key={tool.id}>
        <div className="catalog-info">
          <strong>{tool.name}</strong>
          <small>{tool.description}</small>
          <small>{effects[tool.effect]} · {policies[tool.policy]} · {tool.enabled ? '已启用' : '已停用'}</small>
        </div>
        <button type="button" onClick={() => open({ kind: 'policy', row, tool })}>审核策略</button>
      </div>)}
    </details> : <small>{blocked ? '调整域名访问设置后可重新连接。' : !row.enabled ? '启用服务后可以同步工具。' :
      !ready ? '请先设置发现凭据。' : '尚未同步工具。'}</small>}
  </>
}

function SystemMcp({ policy }: { policy?: DomainPolicy }) {
  const { mcp, scopeLabel, audience } = useCatalog()
  const data = useResource(mcp.list)
  const [action, setAction] = useState<Action>()
  const [notice, setNotice] = useNotice()
  const close = () => setAction(undefined)
  const changed = (text: string) => {
    close()
    setNotice(text)
    data.retry()
  }
  return <>
    {notice}
    <CatalogList title={scopeLabel + ' MCP 服务'} data={data} search={row => [row.name, row.endpoint, ...row.tools.map(tool => tool.name)].join(' ')}
      placeholder="搜索服务、地址或工具" hint={'添加服务并同步工具，逐个审核调用策略。已启用且允许调用的工具将对' + audience + '开放。'}
      actions={<button className="primary" onClick={() => setAction({ kind: 'connection' })}><Plus size={16} />添加服务</button>}
      render={row => <ServiceRow row={row} open={setAction} policy={policy} />} />
    {action?.kind === 'policy' && <ToolEditor row={action.row} tool={action.tool} close={close} changed={changed} />}
    {action?.kind === 'toggle' && <ToggleService row={action.row} close={close} changed={changed} />}
    {action?.kind === 'sync' && <SyncDialog row={action.row} close={close} changed={changed} />}
    {action?.kind === 'test' && <TestConnection row={action.row} close={close} />}
    {(action?.kind === 'connection' || action?.kind === 'credential') &&
      <ConnectionEditor row={action.row} credential={action.kind === 'credential'} close={close} changed={changed} />}
  </>
}

export default function McpPage() {
  const policy = useResource(domainPolicyApi.load)
  return <CatalogPage kind="mcp" globalSettings={<McpDomainPolicy {...policy} />}>
    <SystemMcp policy={policy.value} />
  </CatalogPage>
}
