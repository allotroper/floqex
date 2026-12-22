import { useState } from 'react'
import { Globe, Settings2 } from 'lucide-react'
import { ApiError } from './api'
import { CatalogDialog } from './Catalog'
import { domainPolicyApi, type DomainPolicy } from './catalogApi'
import Select from './Select'
import { LoadState, Message, useNotice } from './ui'

const labels = {
  allowlist: '仅允许白名单域名',
  unrestricted: '不限制域名',
  disabled: '禁用远程 MCP',
}
const options = Object.entries(labels).map(([value, label]) => ({ value, label }))

function validDomain(host: string) {
  const parts = host.split('.')
  return host.length <= 253 && parts.length > 1 && /^[a-z]/i.test(parts[parts.length - 1]) &&
    parts.every(part => /^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/i.test(part)) &&
    !/(^|\.)(localhost|local|internal|home\.arpa)$/i.test(host)
}

function impact(current: DomainPolicy, mode: DomainPolicy['mode'], hosts: string[]) {
  if (mode === 'unrestricted' && current.mode !== mode) {
    return '所有工作空间都可接入任意公网 HTTPS 域名。调用工具时，参数和配置的凭据会发往对应服务。'
  }
  if (mode === 'disabled' && current.mode !== mode) {
    return '系统和所有工作空间都将无法连接远程 MCP 服务。已有服务和工具配置会保留。'
  }
  if (mode === 'allowlist' && (current.mode === 'unrestricted' ||
    (current.mode === 'allowlist' && current.hosts.some(host => !hosts.includes(host))))) {
    return '白名单以外的服务将无法测试连接、同步工具或发起新调用。'
  }
}

function PolicyEditor({ current, close, saved, reload }: {
  current: DomainPolicy
  close: () => void
  saved: () => void
  reload: () => void
}) {
  const [mode, setMode] = useState(current.mode)
  const [text, setText] = useState(current.hosts.join('\n'))
  const [conflict, setConflict] = useState(false)
  const entries = text.split(/[\s,，]+/).filter(Boolean)
  const hosts = [...new Set(entries.map(host => host.toLowerCase()))]
  const invalid = entries.findIndex(host => !validDomain(host))
  const error = invalid >= 0 ? `第 ${invalid + 1} 项不是有效的公网域名。请去掉协议、端口、路径或通配符，不支持 IP 地址。`
    : hosts.length > 256 ? '白名单最多可包含 256 个域名。'
      : mode === 'allowlist' && !hosts.length ? '请至少添加一个域名，或选择其他访问模式。' : ''
  const dirty = mode !== current.mode || text !== current.hosts.join('\n')
  const warning = conflict ? '其他管理员已修改域名设置。重新加载会放弃当前修改，请先复制需保留的内容。'
    : !error ? impact(current, mode, hosts) : undefined

  async function save() {
    if (conflict) return reload()
    try {
      await domainPolicyApi.save({ mode, hosts, revision: current.revision })
      saved()
    } catch (err) {
      if (err instanceof ApiError && err.status === 409) setConflict(true)
      else throw err
    }
  }

  return <CatalogDialog title="配置域名访问" action={conflict ? '重新加载' : '保存设置'} save={save}
    close={conflict ? reload : close} dirty={dirty} warning={warning}
    disabled={!conflict && (!!error || (!dirty && current.source === 'database'))}>
    <p>该设置对系统和所有工作空间生效。远程服务仅支持公网 HTTPS 443 端口。</p>
    <div className="field">访问模式
      <Select label="访问模式" options={options} value={mode} onChange={value => setMode(value as DomainPolicy['mode'])} />
    </div>
    <div className="field">
      <div className="domain-hosts-heading">
        <label htmlFor="mcp-domain-hosts">域名白名单</label>
        <small>{hosts.length} / 256</small>
      </div>
      <textarea id="mcp-domain-hosts" rows={5} placeholder="mcp.example.com" spellCheck={false} autoCapitalize="none"
        aria-invalid={!!error} aria-describedby="mcp-hosts-hint" value={text} onChange={event => setText(event.target.value)} />
      <small id="mcp-hosts-hint">{mode === 'allowlist' ? '仅匹配完整域名，子域名需单独添加。' : '当前模式下白名单会保留，但不生效。'}
        每行一个，也可用逗号分隔。保存时自动去重并转为小写。</small>
      <Message>{error}</Message>
    </div>
    {current.source === 'environment' && <p className="hint">当前使用环境变量。首次保存后，将以管理后台的设置为准。</p>}
  </CatalogDialog>
}

export default function McpDomainPolicy({ value, error, retry }: {
  value?: DomainPolicy
  error: string
  retry: () => void
}) {
  const [editing, setEditing] = useState(false)
  const [notice, setNotice] = useNotice()
  function reload() {
    setEditing(false)
    retry()
  }
  return <>
    {notice}
    <section className="panel domain-policy" aria-label="全局域名访问">
      <div>
        <h2><Globe aria-hidden="true" />全局域名访问
          {value && <span className={'badge ' + value.mode}>{labels[value.mode]}
            {value.mode === 'allowlist' && ` · ${value.hosts.length} 个域名`}</span>}
        </h2>
        <small>适用于系统和所有工作空间{value && (value.source === 'environment' ? ' · 来自环境变量' : ' · 来自管理后台')}</small>
      </div>
      {value ? <button type="button" onClick={() => setEditing(true)}><Settings2 size={16} />配置域名访问</button>
        : <LoadState error={error} retry={retry} />}
    </section>
    {editing && value && <PolicyEditor current={value} close={() => setEditing(false)} reload={reload}
      saved={() => { reload(); setNotice('全局域名访问设置已保存') }} />}
  </>
}
