import { useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { X } from 'lucide-react'
import { connectionLabel, mcpApi, policyLabels, type Connection, type McpTool, type Policy, type Effect, type SyncPreview } from '@/api/mcp'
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
  submit: (action: () => Promise<Connection>) => void
}) {
  const ref = useRef<HTMLDialogElement>(null)
  const service = edit.service
  const tool = edit.kind === 'policy' ? edit.tool : null
  const preview = edit.kind === 'sync' ? edit.preview : null
  const [name, setName] = useState(service?.name ?? '')
  const [endpoint, setEndpoint] = useState(service?.endpoint ?? '')
  const [mode, setMode] = useState(service?.auth_mode ?? 'service')
  const [enabled, setEnabled] = useState(tool?.enabled ?? service?.enabled ?? true)
  const [token, setToken] = useState('')
  const [clear, setClear] = useState(false)
  const [policy, setPolicy] = useState(tool?.policy ?? 'deny')
  const [effect, setEffect] = useState(tool?.effect ?? 'write')
  const [checked, setChecked] = useState(false)
  const [message, setMessage] = useState('')
  const personal = edit.kind === 'credential'
  const reset = !!service && (service.endpoint !== endpoint.trim() || service.auth_mode !== mode)
  const configured = !!service?.credential_configured && !reset
  const title = preview ? '同步工具预览' : tool ? '工具策略' : personal ? '我的凭据' : service ? '编辑 MCP 服务' : '添加 MCP 服务'
  const warning = reset ? '修改地址或凭据模式会清除已有凭据和工具，需要重新同步。'
    : edit.kind === 'connection' && service && (clear || token) ? '变更服务令牌会使现有工具和绑定失效，需要重新同步并审核。'
    : clear ? '清除后，依赖此凭据的调用可能失败。'
      : tool && enabled && policy === 'auto' && effect === 'write' ? '此工具可在无需确认的情况下修改外部数据。' : ''

  useLayoutEffect(() => {
    const dialog = ref.current!
    dialog.showModal()
    return () => dialog.close()
  }, [])

  function save(event: FormEvent) {
    event.preventDefault()
    if (busy || (warning && !checked)) return
    const api = mcpApi(workspace)
    if (edit.kind === 'sync') {
      submit(() => api.sync(edit.service, edit.preview.preview_id))
      return
    }
    if (edit.kind === 'policy') {
      submit(() => api.configure(edit.service, edit.tool.id, { enabled, policy, effect }))
      return
    }
    if (token && !/^[!-~]{1,4096}$/.test(token)) return setMessage('令牌只能包含可见的英文字符、数字或符号，不能有空格。')
    if (edit.kind === 'credential') {
      if (!clear && !token) return setMessage('请输入个人令牌。')
      submit(() => api.credential(edit.service, clear ? '' : token))
      return
    }
    if (!name.trim() || Array.from(name.trim()).length > 80) return setMessage('请输入 1 到 80 个字符的名称。')
    if (!endpointValid(endpoint.trim())) return setMessage('请输入使用默认端口的 HTTPS 地址，不包含凭据、查询参数或片段。')
    submit(() => api.save({
      name: name.trim(), endpoint: endpoint.trim(), auth_mode: mode, enabled,
      ...(mode === 'service' && (clear || token) ? { token: clear ? '' : token } : {}),
    }, service))
  }

  return <dialog ref={ref} className="modal resource-dialog mcp-dialog" aria-labelledby="mcp-dialog-heading"
    onCancel={event => { event.preventDefault(); if (!busy) close() }}
    onClick={event => { if (event.target === event.currentTarget && !busy) close() }}>
    <form onSubmit={save} onChange={() => setMessage('')} autoComplete="off">
      <h2 id="mcp-dialog-heading">{title}</h2>
      <button type="button" className="modal-close" aria-label="关闭" disabled={busy} onClick={close}><X size={18} /></button>
      <fieldset disabled={busy}>
        {preview && <>
          <p>{service?.name} · {preview.unchanged} 个工具保持不变</p>
          <div className="mcp-preview">
            {([['新增', preview.added], ['变更', preview.changed], ['移除', preview.removed]] as const).map(([label, names]) =>
              <div key={label}><strong>{label} {names.length}</strong><span>{names.join('、') || '—'}</span></div>)}
          </div>
          <div className="mcp-warning"><p>新增和变更的工具将停用，审核后才能启用。移除的工具将立即不可用。未变更的工具保留当前策略。</p></div>
        </>}
        {edit.kind === 'connection' && <>
          <div className="form-group">
            <label htmlFor="mcp-name">服务名称</label>
            <input id="mcp-name" value={name} placeholder="例如，团队日历" onChange={e => setName(e.target.value)} />
          </div>
          <div className="form-group">
            <label htmlFor="mcp-url">服务地址</label>
            <input id="mcp-url" inputMode="url" spellCheck={false} value={endpoint} placeholder="https://example.com/mcp"
              onChange={e => { setEndpoint(e.target.value); setChecked(false); setClear(false); setToken('') }} />
            <small>使用 HTTPS，地址中不要包含令牌或查询参数。</small>
          </div>
          <div className="form-group">
            <label htmlFor="mcp-mode">凭据模式</label>
            <Select id="mcp-mode" aria-label="凭据模式" value={mode} options={[
              { value: 'service', label: '服务账号' }, { value: 'personal', label: '个人凭据' },
            ]} onChange={v => { setMode(v === 'service' ? 'service' : 'personal'); setToken(''); setClear(false); setChecked(false) }} />
            <small>{mode === 'service' ? '此工作空间内的调用使用同一个服务账号。' : '保存后，每位成员需要单独设置自己的凭据。'}</small>
          </div>
        </>}
        {personal && <p>{connectionLabel(edit.service)} · 仅供你在当前工作空间发起的任务使用</p>}
        {(personal || (edit.kind === 'connection' && mode === 'service')) &&
          <div className="form-group">
            <label htmlFor="mcp-token">{personal ? '个人令牌' : '服务令牌（可选）'}</label>
            <input type="password" id="mcp-token" autoComplete="new-password" disabled={clear}
              placeholder={configured ? '已设置，输入新令牌可替换' : '输入 Bearer 令牌'} value={token}
              onChange={e => setToken(e.target.value)} />
            {!personal && configured && <small>留空保留原凭据。</small>}
          </div>}
        {!preview && !tool && configured && mode === (personal ? 'personal' : 'service') &&
          <Checkbox label="清除已保存的凭据" checked={clear} onChange={value => { setClear(value); setToken(''); setChecked(false) }} />}
        {tool && <>
          <p>{service?.name} · {tool.name}</p>
          <div className="form-group">
            <label htmlFor="mcp-effect">操作类型</label>
            <Select id="mcp-effect" aria-label="操作类型" value={effect} onChange={v => { setEffect(v as Effect); setChecked(false) }}
              options={[{ value: 'write', label: '写入' }, { value: 'read', label: '只读' }]} />
            <small>可能修改外部数据时请选择写入。</small>
          </div>
          <div className="form-group">
            <label htmlFor="mcp-policy">调用策略</label>
            <Select id="mcp-policy" aria-label="调用策略" value={policy} onChange={v => { setPolicy(v as Policy); setChecked(false) }}
              options={Object.entries(policyLabels).map(([value, label]) => ({ value, label }))} />
            <small>保存后，已绑定该工具的智能体会自动使用最新策略，无需重新发布。</small>
          </div>
        </>}
        {!preview && !personal && <Checkbox label={tool ? '启用工具' : '启用服务'} checked={enabled}
          onChange={value => { setEnabled(value); setChecked(false) }} />}
        {edit.kind === 'connection' && service && !warning && service.enabled !== enabled && !!service.tools.length &&
          <small>{enabled ? '启用后，各工具将按当前策略提供服务。' : '停用后，所有智能体都将无法调用该服务的工具。'}</small>}
        {warning && <div className="mcp-warning"><p>{warning}</p>
          <Checkbox label="我已确认上述影响" checked={checked} onChange={setChecked} />
        </div>}
        {(message || error) && <div role="alert" className="error-msg">{message || error}</div>}
        <div className="mcp-buttons">
          <button type="button" className="btn btn-secondary" onClick={close}>取消</button>
          <button type="submit" disabled={!!warning && !checked} className="btn btn-primary">{busy ? '处理中…' : preview ? '确认同步' : '保存'}</button>
        </div>
      </fieldset>
    </form>
  </dialog>
}
