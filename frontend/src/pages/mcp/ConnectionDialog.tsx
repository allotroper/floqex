import { useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { X } from 'lucide-react'
import {
  authLabels, canEnableAdded, connectionLabel, mcpApi, policyLabels, validApiKeyHeader,
  type AuthType, type Connection, type McpTool, type Policy, type Effect, type SyncPreview,
} from '@/api/mcp'
import Select from '@/components/Select'
import Checkbox from '@/components/Checkbox'

export type Edit =
  | { kind: 'sync'; service: Connection; preview: SyncPreview }
  | { kind: 'connection'; service?: Connection }
  | { kind: 'credential'; service: Connection }
  | { kind: 'policy'; service: Connection; tool: McpTool }

function endpointValid(value: string) {
  try {
    const url = new URL(value)
    return url.protocol === 'https:' && !url.port && !/[?#@\s\\]/.test(value) && new TextEncoder().encode(value).length <= 2048
  } catch { return false }
}

export default function ConnectionDialog({ workspace, edit, busy, error, close, submit }: {
  workspace: string
  edit: Edit
  busy: boolean
  error: string
  close: () => void
  submit: (action: () => Promise<Connection>, enableAdded?: boolean) => void
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const ordinarySync = useRef<HTMLButtonElement>(null)
  const service = edit.service
  const tool = edit.kind === 'policy' ? edit.tool : null
  const preview = edit.kind === 'sync' ? edit.preview : null
  const enableAdded = edit.kind === 'sync' && canEnableAdded(edit.service, edit.preview)
  const [batch, setBatch] = useState(false)
  const [name, setName] = useState(service?.name ?? '')
  const [endpoint, setEndpoint] = useState(service?.endpoint ?? '')
  const [mode, setMode] = useState(service?.auth_mode ?? 'service')
  const [auth, setAuth] = useState<AuthType>(service?.auth_type ?? 'none')
  const [header, setHeader] = useState(service?.api_key_header ?? '')
  const [enabled, setEnabled] = useState(service?.enabled ?? true)
  const [token, setToken] = useState('')
  const [clear, setClear] = useState(false)
  const [policy, setPolicy] = useState(tool?.policy ?? 'deny')
  const [effect, setEffect] = useState(tool?.effect ?? 'write')
  const [checked, setChecked] = useState(false)
  const [message, setMessage] = useState('')
  const personal = edit.kind === 'credential'
  const customHeader = auth === 'api_key'
  const headerName = customHeader ? header.trim().toLowerCase() : undefined
  const missingHeader = edit.kind === 'connection' && customHeader && !headerName
  const secretLabel = customHeader ? '请求头值' : personal ? '个人 Bearer Token' : 'Bearer Token'
  const secretPrompt = customHeader ? '请输入请求头值' : '请输入 Bearer Token'
  const reset = !!service && (service.endpoint !== endpoint.trim() || service.auth_mode !== mode ||
    service.auth_type !== auth || service.api_key_header !== headerName)
  const configured = !!service?.credential_configured && !reset
  const title = preview ? '同步工具预览' : tool ? '工具策略' : personal ? '我的凭据' : service ? '编辑 MCP 服务' : '添加 MCP 服务'
  const rebind = '旧绑定将失效，依赖这些工具的智能体将无法启动。请重新同步并启用工具，在编排中替换旧绑定并重新发布。'
  const warning = reset ? '修改服务地址、调用身份或认证设置会清除原有凭据和工具。' + rebind
    : edit.kind === 'connection' && service && token ? '提交新服务凭据会重置工具列表。' + rebind
    : clear ? '清除后，依赖此凭据的调用可能失败。'
    : tool?.enabled && policy === 'auto' && effect === 'write' ? '此工具可在无需确认的情况下修改外部数据。' : ''

  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    ordinarySync.current?.focus({ preventScroll: true })
    return () => dialog.close()
  }, [])

  function resetInput() {
    setToken('')
    setChecked(false)
    setMessage('')
  }

  function sync(added: boolean) {
    if (edit.kind !== 'sync' || busy || (added && !enableAdded)) return
    setBatch(added)
    submit(() => mcpApi(workspace).sync(edit.service, edit.preview, added), added)
  }

  function save(event: FormEvent) {
    event.preventDefault()
    if (busy || missingHeader || (warning && !checked)) return
    if (edit.kind === 'sync') return sync(false)
    const api = mcpApi(workspace)
    if (edit.kind === 'policy') {
      submit(() => api.configure(edit.service, edit.tool.id, { policy, effect }))
      return
    }
    if (token && !/^[!-~]{1,4096}$/.test(token)) return setMessage('凭据限 4096 个英文字符、数字或符号，不能包含空格。')
    if (edit.kind === 'credential') {
      if (!clear && !token) return setMessage(secretPrompt + '。')
      submit(() => api.credential(edit.service, clear ? '' : token))
      return
    }
    if (!name.trim() || Array.from(name.trim()).length > 80) return setMessage('请输入 1 到 80 个字符的名称。')
    if (!endpointValid(endpoint.trim())) return setMessage('请输入使用默认端口的 HTTPS 地址，不包含凭据、查询参数或片段。')
    if (customHeader && !validApiKeyHeader(header.trim())) return setMessage('请求头名称无效或已被系统保留，请更换名称。')
    if (mode === 'service' && auth !== 'none' && !configured && !token) return setMessage(secretPrompt + '。')
    submit(() => api.save({
      name: name.trim(), endpoint: endpoint.trim(), auth_mode: mode, auth_type: auth, enabled,
      ...(customHeader ? { api_key_header: headerName } : {}),
      ...(mode === 'service' && auth !== 'none' && token ? { token } : {}),
    }, service))
  }

  return <dialog ref={ref} className="modal resource-dialog mcp-dialog" aria-labelledby="mcp-dialog-heading"
    onCancel={event => { event.preventDefault(); if (!busy) close() }}
    onClick={event => { if (event.target === event.currentTarget && !busy) close() }}>
    <form className={edit.kind === 'connection' ? 'mcp-connection' : undefined}
      onSubmit={save} onChange={() => setMessage('')} autoComplete="off">
      <h2 id="mcp-dialog-heading">{title}</h2>
      <button type="button" className="modal-close" aria-label="关闭" disabled={busy} onClick={close}><X size={18} /></button>
      <div className="mcp-fields"><fieldset disabled={busy}>
        {preview && <>
          <p>{service?.name} · {preview.unchanged} 个工具定义未变</p>
          <div className="mcp-preview">
            {([['新增', preview.added], ['变更', preview.changed], ['移除', preview.removed]] as const).map(([label, names]) =>
              <div key={label}><strong>{label} {names.length}</strong><span>{names.join('、') || '—'}</span></div>)}
          </div>
          <div className="mcp-warning">
            <p>选择「确认同步」时，新增和变更的工具默认停用，其他工具保留原策略。移除的工具将不可用。</p>
            {!!(preview.changed.length || preview.removed.length) &&
              <p>绑定了变更或移除工具的智能体可能无法启动。请重新审核并启用变更的工具，或在编排中移除失效绑定并重新发布。</p>}
            {enableAdded && <p>「同步并启用新增工具」只启用本次新增的工具，调用时默认由发起人确认。变更的工具仍需重新审核。</p>}
          </div>
        </>}
        {edit.kind === 'connection' && <>
          <div className="form-group">
            <label htmlFor="mcp-name">服务名称</label>
            <input id="mcp-name" value={name} placeholder="例如，团队日历" onChange={e => setName(e.target.value)} />
          </div>
          <div className="form-group">
            <label htmlFor="mcp-url">服务地址</label>
            <input id="mcp-url" inputMode="url" spellCheck={false} value={endpoint} placeholder="https://example.com/mcp"
              onChange={e => { setEndpoint(e.target.value); resetInput() }} />
            <small>使用 HTTPS，地址中不要包含密钥或查询参数。</small>
          </div>
          <div>
            <div className="mcp-auth-fields">
              <div className="form-group">
                <label htmlFor="mcp-mode">调用身份</label>
                <Select id="mcp-mode" aria-label="调用身份" value={mode} options={[
                  { value: 'service', label: '服务账号' }, { value: 'personal', label: '个人凭据' },
                ]} onChange={value => {
                  setMode(value === 'service' ? 'service' : 'personal')
                  if (value === 'personal' && auth === 'none') setAuth('bearer')
                  resetInput()
                }} />
              </div>
              <div className="form-group">
                <label htmlFor="mcp-auth">认证方式</label>
                <Select id="mcp-auth" aria-label="认证方式" value={auth}
                  options={Object.entries(authLabels).filter(([type]) => mode === 'service' || type !== 'none')
                    .map(([value, label]) => ({ value, label }))}
                  onChange={value => { setAuth(value as AuthType); resetInput() }} />
              </div>
            </div>
            <small>{mode === 'service' ? '此工作空间内的调用使用同一个服务账号。' : '保存后，每位成员需在「我的凭据」中单独配置。'}</small>
          </div>
          {customHeader && <div className="form-group">
            <label htmlFor="mcp-key-header">请求头名称</label>
            <input id="mcp-key-header" spellCheck={false} autoCapitalize="none" placeholder="例如 X-API-Key" aria-required="true"
              value={header} onChange={e => { setHeader(e.target.value); resetInput() }} />
            <small>以英文字母开头，可含字母、数字和连字符，最长 64 个字符。请避开系统保留名称。</small>
          </div>}
        </>}
        {personal && <p>{connectionLabel(edit.service)} · 仅供你在当前工作空间发起的任务使用
          {customHeader && <small>请求头名称为 {headerName}</small>}</p>}
        {(personal || (edit.kind === 'connection' && mode === 'service' && auth !== 'none')) &&
          <div className="form-group">
            <label htmlFor="mcp-token">{secretLabel}</label>
            <input type="password" id="mcp-token" autoComplete="new-password" disabled={clear}
              placeholder={configured ? '已设置，输入新凭据可替换' : secretPrompt} value={token}
              onChange={e => { setToken(e.target.value); setChecked(false) }} />
            <small>{customHeader ? '请求头值将加密保存，调用时原样发送。' : '只填写令牌，无需添加 Bearer 前缀。'}
              {!personal && configured && '留空保留原凭据。'}</small>
          </div>}
        {personal && configured &&
          <Checkbox label="清除已保存的凭据" checked={clear} onChange={value => { setClear(value); setToken(''); setChecked(false) }} />}
        {tool && <>
          <p>{service?.name} · {tool.name}</p>
          <div className="form-group">
            <label htmlFor="mcp-effect">操作类型</label>
            <Select id="mcp-effect" aria-label="操作类型" value={effect} onChange={v => { setEffect(v as Effect); setChecked(false) }}
              options={[{ value: 'write', label: '写入' }, { value: 'read', label: '只读' }]} />
            <small>只读和写入都可运行。搜索、查询可选只读。可能修改外部数据时请选择写入，结果不明时需人工核对，系统不会自动重发。</small>
          </div>
          <div className="form-group">
            <label htmlFor="mcp-policy">调用策略</label>
            <Select id="mcp-policy" aria-label="调用策略" value={policy} onChange={v => { setPolicy(v as Policy); setChecked(false) }}
              options={Object.entries(policyLabels).map(([value, label]) => ({ value, label }))} />
            <small>{!tool.enabled ? '保存策略后工具仍为停用状态，可在工具列表中启用。'
              : policy === 'deny' ? '禁止调用后，绑定此工具的智能体将无法启动。恢复允许调用的策略后即可继续使用原绑定。'
              : '仅修改操作类型或调用策略，无需重新绑定或发布。新调用使用最新设置。'}</small>
            {(policy !== tool.policy || effect !== tool.effect) && <small>变更后，按原设置生成的待执行调用及审批将失效。</small>}
          </div>
        </>}
        {edit.kind === 'connection' && <Checkbox label="启用服务" checked={enabled}
          onChange={value => { setEnabled(value); setChecked(false) }} />}
        {edit.kind === 'connection' && service && !warning && service.enabled !== enabled && !!service.tools.length &&
          <small>{enabled ? '启用后，各工具将按当前策略提供服务。' : '停用后，绑定该服务工具的智能体将无法启动。恢复服务后可继续使用原绑定。'}</small>}
      </fieldset></div>
      {warning && <div className="mcp-warning"><p>{warning}</p>
        <Checkbox label="我已确认上述影响" disabled={busy} checked={checked} onChange={setChecked} />
      </div>}
      {(message || error) && <div role="alert" className="error-msg">{message || error}</div>}
      <div className={preview && enableAdded ? 'mcp-buttons mcp-sync-actions' : 'mcp-buttons'}>
        <button type="button" className="btn btn-secondary" disabled={busy} onClick={close}>取消</button>
        <button type="submit" ref={preview ? ordinarySync : undefined} disabled={busy || missingHeader || (!!warning && !checked)}
          className={enableAdded ? 'btn btn-secondary' : 'btn btn-primary'}>{busy && !batch ? '处理中…' : preview ? '确认同步' : '保存'}</button>
        {enableAdded && <button type="button" className="btn btn-primary" disabled={busy} onClick={() => sync(true)}>
          {busy && batch ? '处理中…' : '同步并启用新增工具'}
        </button>}
      </div>
    </form>
  </dialog>
}
