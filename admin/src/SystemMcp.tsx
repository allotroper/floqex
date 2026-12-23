import { useCallback, useRef, useState } from 'react'
import { Plus, Plug } from 'lucide-react'
import { ApiError, errorText } from './api'
import { domainPolicyApi, effects, policies, validApiKeyHeader, type Connection, type DomainPolicy, type Tool, type ToolPolicy } from './catalogApi'
import { CatalogDialog, CatalogList } from './Catalog'
import McpDomainPolicy from './McpDomainPolicy'
import { useResource } from './useResource'
import { CatalogPage, useCatalog } from './WorkspaceCatalog'
import Select from './Select'
import { LoadState, Message, Password, Toggle, useNotice } from './ui'

type Action =
  | { kind: 'connection'; row?: Connection }
  | { kind: 'credential' | 'test' | 'sync' | 'toggle'; row: Connection }
  | { kind: 'policy' | 'enable'; row: Connection; tool: Tool }
  | { kind: 'refresh'; message: string }
type Handlers = { close: () => void; changed: (message: string) => void }

const identities = { service: '服务账号', personal: '个人凭据' }
const authentication = { none: '无需认证', bearer: 'Bearer Token', api_key: '自定义请求头' }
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
  const [authType, setAuthType] = useState(row?.auth_type ?? 'none')
  const [header, setHeader] = useState(row?.api_key_header ?? '')
  const [enabled, setEnabled] = useState(row?.enabled ?? true)
  const [token, setToken] = useState('')
  const [clear, setClear] = useState(false)
  const customHeader = authType === 'api_key'
  const headerName = customHeader ? header.trim().toLowerCase() : ''
  const invalidHeader = !!headerName && !validApiKeyHeader(header.trim())
  const valueLabel = customHeader ? '请求头值' : 'Bearer Token'
  const reset = !!row && (endpoint.trim() !== row.endpoint || mode !== row.auth_mode ||
    authType !== row.auth_type || headerName !== (row.api_key_header || ''))
  const configured = row?.credential_configured && !reset
  const needsToken = authType !== 'none' && (credential || mode === 'service')
  const missingToken = needsToken && !clear && !token && (credential || !configured)
  const dirty = reset || !!token || clear || name !== (row?.name ?? '') || enabled !== (row?.enabled ?? true) ||
    (!row && authType !== 'none')
  const rebind = '旧绑定将失效，依赖这些工具的智能体将无法启动。请重新同步并启用工具，通知智能体所有者在编排中替换旧绑定并重新发布。'
  const warning = reset ? '变更服务地址、调用身份、认证方式或请求头将清除已有凭据和工具。' + rebind
    : credential ? clear ? '清除后，后台测试连接或同步工具前需重新设置发现凭据。' : ''
      : row && token ? '提交新服务凭据会重置工具列表。' + rebind
        : row && enabled !== row.enabled && row.tools.length
          ? serviceAvailability(enabled, audience) + serviceChangeHint(enabled) : ''

  function clearInput() {
    setToken('')
    setClear(false)
  }

  async function save() {
    if (token && !/^[!-~]{1,4096}$/.test(token)) throw new ApiError('凭据只能包含可见的英文字符、数字或符号，最多 4096 个字符。')
    if (credential && row) {
      await mcp.credential(row, clear ? '' : token)
      changed(clear ? '发现凭据已清除' : '发现凭据已保存')
      return
    }
    if (!name.trim() || Array.from(name.trim()).length > 80) throw new ApiError('请输入 1 到 80 个字符的服务名称。')
    if (!validAddress(endpoint.trim())) throw new ApiError('请输入默认端口的 HTTPS 地址，不含凭据、查询参数或片段。')
    await mcp.save({
      name: name.trim(), endpoint: endpoint.trim(), auth_mode: mode, auth_type: authType, enabled,
      ...(customHeader ? { api_key_header: headerName } : {}),
      ...(needsToken && token ? { token } : {}),
    }, row)
    changed(row?.tools.length && (reset || token) ? '服务已保存，原工具绑定已失效。请同步并启用工具，通知智能体所有者重新绑定并发布。'
      : row ? scopeLabel + ' MCP 服务已保存' : '服务已添加，请同步并审核工具')
  }

  return <CatalogDialog title={credential ? '设置发现凭据' : (row ? '编辑' : '添加') + scopeLabel + ' MCP 服务'}
    action="保存" save={save} dirty={dirty} warning={warning} close={close}
    disabled={!dirty || missingToken || (customHeader && !headerName) || invalidHeader}>
    {credential ? <>
      <p className="subject">{row?.name} · {row?.endpoint}</p>
      <p>此凭据仅供当前管理员测试连接和同步工具。前台成员调用时使用各自的个人凭据。</p>
      {customHeader && <p>请求头名称为 <code>{headerName}</code>。</p>}
    </> : <>
      <label className="field">服务名称
        <input value={name} onChange={e => setName(e.target.value)} placeholder="例如，团队日历" />
      </label>
      <label className="field">服务地址
        <input inputMode="url" spellCheck={false} value={endpoint} onChange={e => { setEndpoint(e.target.value); clearInput() }}
          placeholder="https://example.com/mcp" />
        <small>请输入符合全局域名访问设置的公网 HTTPS 地址。</small>
      </label>
      <div className="field">
        <div className="fields">
          <div className="field">调用身份
            <Select label="调用身份" options={options(identities)} value={mode} onChange={value => {
              setMode(value as Connection['auth_mode'])
              if (value === 'personal' && authType === 'none') setAuthType('bearer')
              clearInput()
            }} />
          </div>
          <div className="field">认证方式
            <Select label="认证方式" value={authType} options={options(authentication).filter(o => mode === 'service' || o.value !== 'none')}
              onChange={value => { setAuthType(value as Connection['auth_type']); clearInput() }} />
          </div>
        </div>
        <small>{mode === 'personal' ? '保存后，请为测试和同步设置发现凭据。前台成员单独配置个人凭据。' :
          audience + '的成员通过同一个服务账号调用，请限制账号权限。'}</small>
      </div>
      {customHeader && <div className="field">
        <label htmlFor="mcp-key-header">请求头名称</label>
        <input id="mcp-key-header" required autoComplete="off" spellCheck={false} autoCapitalize="none" value={header}
          aria-invalid={invalidHeader} aria-describedby="mcp-header-help"
          onChange={e => { setHeader(e.target.value); clearInput() }} placeholder="例如 X-API-Key" />
        <small id="mcp-header-help">长度为 1–64 个字符，以英文字母开头，仅支持英文字母、数字和连字符。</small>
        {invalidHeader && <Message>请检查请求头名称的格式，并避开系统保留名称。</Message>}
      </div>}
    </>}
    {needsToken && <>
      <div className="field">
        <Password key={authType + endpoint + header} id="mcp-token" label={valueLabel}
          disabled={clear} autoComplete="new-password" value={token} onChange={e => setToken(e.target.value)}
          placeholder={configured ? '已设置，输入新值可替换' : customHeader ? '请输入请求头值' : '请输入 Bearer Token'} />
        <small>{customHeader ? '请求头值将加密保存，调用时原样发送。' : '只填写令牌，不加 Bearer 前缀。'}
          {configured && !credential && '留空保留现有凭据，选择「无需认证」可清除。'}</small>
      </div>
      {credential && configured && <Toggle title="清除已保存的凭据" hint="保存后生效" value={clear} change={value => { setToken(''); setClear(value) }} />}
    </>}
    {!credential && <Toggle title="启用服务" hint="启用后可以同步工具。请单独审核每个工具的调用策略。"
      value={enabled} change={setEnabled} />}
  </CatalogDialog>
}

const automaticWrite = '此工具可以在无需确认的情况下修改外部数据。'

function ToolEditor({ row, tool, close, save }: {
  row: Connection; tool: Tool; close: () => void; save: (next: ToolPolicy) => Promise<void>
}) {
  const [policy, setPolicy] = useState(tool.policy)
  const [effect, setEffect] = useState(tool.effect)
  const dirty = policy !== tool.policy || effect !== tool.effect
  return <CatalogDialog title="审核策略" close={close} action="保存策略" dirty={dirty} disabled={!dirty}
    warning={tool.enabled && policy === 'auto' && effect === 'write' ? automaticWrite : ''}
    save={() => save({ policy, effect, enabled: tool.enabled })}>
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
      <small>只读和写入都可运行。可能修改外部数据时请选择写入，结果不明时需人工核对，系统不会自动重发。</small>
    </div>
    <div className="field">调用策略
      <Select label="调用策略" value={policy} options={options(policies)} onChange={value => setPolicy(value as Tool['policy'])} />
    </div>
    {policy === 'deny' ? <p className="hint">当前策略禁止调用，即使启用工具，绑定它的智能体也无法启动。</p> :
      !tool.enabled && <p className="hint">保存策略后工具仍为停用状态，可在工具清单中启用。</p>}
    <p className="hint">仅修改操作类型或调用策略，无需重新绑定或发布。按旧策略生成的待执行调用及其审批将失效。</p>
  </CatalogDialog>
}

function SyncDialog({ row, close, changed, reload }: Handlers & { row: Connection; reload: () => void }) {
  const { mcp, audience } = useCatalog()
  const [stale, setStale] = useState('')
  const load = useCallback(async (signal: AbortSignal) => {
    try {
      return await mcp.preview(row, signal)
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) return null
      throw err
    }
  }, [mcp, row])
  const data = useResource(load)
  const preview = data.value
  const conflict = '服务或工具已变更，请刷新服务列表并重新预览。'
  if (preview === null || stale) return <CatalogDialog title="同步工具预览" close={close} action="刷新服务列表"
    save={async () => { close(); reload() }}><Message>{stale || conflict}</Message></CatalogDialog>
  if (!preview) return <CatalogDialog title="同步工具预览" close={close}><LoadState error={data.error} retry={data.retry} /></CatalogDialog>
  const changes = preview.added.length + preview.changed.length + preview.removed.length
  const sync = async (enableAdded: boolean) => {
    try {
      await mcp.sync(row, preview, enableAdded)
      changed(enableAdded ? '已同步并启用 ' + preview.added.length + ' 个新增工具'
        : preview.added.length || preview.changed.length ? '同步完成，请审核新增或变更的工具' : '同步完成')
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) setStale(conflict)
      else if (err instanceof ApiError && err.code === 'sync_unverified') setStale(err.message)
      else throw err
    }
  }
  return <CatalogDialog title="同步工具预览" close={close} action="确认同步" disabled={!changes}
    save={() => sync(false)} extraAction={preview.added.length ? { label: '同步并启用新增工具', run: () => sync(true) } : undefined}>
    <p className="subject">{row.name} · {preview.unchanged} 个工具定义未变</p>
    {([['新增', preview.added], ['变更', preview.changed], ['移除', preview.removed]] as const).map(([label, names]) =>
      names.length > 0 && <div key={label}><strong>{label} {names.length}</strong><p>{names.join('、')}</p></div>)}
    {!!preview.removed.length && <p className="hint warning">移除的工具将在{audience}失效。</p>}
    {!!changes && <p>选择「确认同步」后，新增和变更的工具默认停用，未变更的工具保留原策略。</p>}
    {!!preview.added.length && <div className="hint">
      <small>「同步并启用新增工具」只启用本次新增的工具，调用时默认由发起人确认。变更的工具仍需重新审核。</small>
    </div>}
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
  const { name, endpoint, auth_mode, auth_type, api_key_header, enabled } = row
  const verb = enabled ? '停用' : '启用'
  return <CatalogDialog title={verb + scopeLabel + ' MCP 服务'} close={close} danger={enabled} action={'确认' + verb}
    save={async () => {
      await mcp.save({ name, endpoint, auth_mode, auth_type, ...(auth_type === 'api_key' ? { api_key_header } : {}), enabled: !enabled }, row)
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

function ServiceRow({ row, open, policy, toggle, pending, failure }: {
  row: Connection; open: (action: Action) => void; policy?: DomainPolicy
  toggle: (tool: Tool) => void; pending?: Tool; failure?: { tool: Tool; message: string }
}) {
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
        <small>{identities[row.auth_mode]} · {authentication[row.auth_type]}
          {row.auth_type === 'api_key' && '（' + row.api_key_header + '）'}
          {row.auth_type !== 'none' && ' · ' + (personal ? '发现凭据' : '服务凭据') + (row.credential_configured ? '已设置' : '未设置')}</small>
      </div>
      <fieldset className="actions" disabled={!!pending}>
        <button className="plain" onClick={() => open({ kind: 'connection', row })}>编辑</button>
        {personal && <button className="plain" onClick={() => open({ kind: 'credential', row })}>发现凭据</button>}
        <button className="plain" disabled={!ready} onClick={() => open({ kind: 'test', row })}>测试连接</button>
        <button className="plain accent" disabled={!ready} onClick={() => open({ kind: 'sync', row })}>同步工具</button>
        <button className={row.enabled ? 'plain negative' : 'plain'} onClick={() => open({ kind: 'toggle', row })}>
          {row.enabled ? '停用' : '启用'}
        </button>
      </fieldset>
    </div>
    {row.tools.length ? <details className="catalog-tools">
      <summary>工具清单 · {policy ? `前台可用 ${available} / ${row.tools.length}` : `共 ${row.tools.length} 项`}</summary>
      {row.tools.map(tool => <div className="catalog-item" key={tool.id}>
        <div className="catalog-info">
          <strong>{tool.name}</strong>
          <small>{tool.description}</small>
          <small>{effects[tool.effect]} · {policies[tool.policy]} · {tool.enabled ? '已启用' : '已停用'}</small>
          {failure?.tool === tool && <Message>{failure.message}</Message>}
        </div>
        <fieldset className="actions" disabled={!!pending} aria-label={tool.name}>
          <button type="button" onClick={() => open({ kind: 'policy', row, tool })}>审核策略</button>
          <button type="button" className={tool.enabled ? 'negative' : 'accent'} onClick={() => toggle(tool)}
            title={!tool.enabled && tool.policy === 'deny' ? '启用后仍禁止调用，请先审核策略。' : undefined}>
            {pending === tool ? '处理中…' : tool.enabled ? '停用' : '启用'}
          </button>
        </fieldset>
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
  const submitting = useRef(false)
  const [pending, setPending] = useState<Tool>()
  const [failure, setFailure] = useState<{ tool: Tool; message: string }>()
  const close = () => setAction(undefined)
  const changed = (text: string) => {
    close()
    setNotice(text)
    data.retry()
  }
  async function saveTool(row: Connection, tool: Tool, next: ToolPolicy) {
    if (submitting.current) return
    submitting.current = true
    setPending(tool)
    setFailure(undefined)
    setNotice('')
    try {
      const saved = await mcp.configure(row, tool, next)
      data.setValue(rows => rows?.map(item => item === row ? saved : item))
      close()
      setNotice(next.enabled === tool.enabled ? '工具策略已保存' : !next.enabled ? '工具已停用' :
        next.policy === 'deny' ? '工具已启用，当前策略仍禁止调用' : '工具已启用')
    } catch (err) {
      if (err instanceof ApiError && (err.status === 409 || !err.status)) {
        setAction({ kind: 'refresh', message: err.status === 409 ? '服务或工具已变更，请刷新服务列表后重试。' : err.message })
      } else throw err
    } finally {
      submitting.current = false
      setPending(undefined)
    }
  }
  function toggleTool(row: Connection, tool: Tool) {
    const { enabled, policy, effect } = tool
    if (!enabled && policy === 'auto' && effect === 'write') {
      setAction({ kind: 'enable', row, tool })
      return
    }
    void saveTool(row, tool, { enabled: !enabled, policy, effect }).catch(err => setFailure({ tool, message: errorText(err) }))
  }
  return <>
    {notice}
    <CatalogList title={scopeLabel + ' MCP 服务'} data={data} search={row => [row.name, row.endpoint, ...row.tools.map(tool => tool.name)].join(' ')}
      placeholder="搜索服务、地址或工具" hint={'添加服务并同步工具，逐个审核调用策略。已启用且允许调用的工具将对' + audience + '开放。'}
      actions={<button className="primary" disabled={!!pending} onClick={() => setAction({ kind: 'connection' })}><Plus size={16} />添加服务</button>}
      render={row => <ServiceRow row={row} open={setAction} policy={policy} pending={pending} failure={failure}
        toggle={tool => toggleTool(row, tool)} />} />
    {action?.kind === 'policy' && <ToolEditor row={action.row} tool={action.tool} close={close}
      save={next => saveTool(action.row, action.tool, next)} />}
    {action?.kind === 'enable' && <CatalogDialog title="启用工具" action="确认启用" close={close} warning={automaticWrite}
      save={() => saveTool(action.row, action.tool, { enabled: true, policy: action.tool.policy, effect: action.tool.effect })}>
      <p className="subject">{action.row.name} / {action.tool.name}</p>
      <p>启用后将沿用「可写入」和「自动执行」策略。</p>
    </CatalogDialog>}
    {action?.kind === 'refresh' && <CatalogDialog title="检查工具状态" close={close} action="刷新服务列表"
      save={async () => { close(); data.retry() }}><Message>{action.message}</Message></CatalogDialog>}
    {action?.kind === 'toggle' && <ToggleService row={action.row} close={close} changed={changed} />}
    {action?.kind === 'sync' && <SyncDialog row={action.row} close={close} changed={changed} reload={data.retry} />}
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
