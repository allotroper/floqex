import { Server } from 'lucide-react'
import type { ServerConfig } from './api'
import { Message } from './ui'

export const automaticServer: ServerConfig = { url: '', api_prefix: '/api' }

// Check the original text before URL parsing, which accepts shorthand IPs
// and silently removes some paths and escaped dot segments.
function validOrigin(url: string) {
  const parts = /^https?:\/\/([a-z0-9.-]+|\[[a-f0-9:.]+\])(?::([0-9]+))?\/?$/i.exec(url)
  if (!parts || url.length > 512 || (parts[2] && Number(parts[2]) < 1)) return false
  const host = parts[1].toLowerCase()
  try {
    const parsed = new URL(url)
    if (host.startsWith('[')) return true
    return parsed.hostname === host && host.length <= 253 &&
      host.split('.').every(label => /^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))
  } catch {
    return false
  }
}

export function serverInput(draft: ServerConfig): ServerConfig | string {
  const url = draft.url.trim()
  if (!url) return automaticServer
  if (url.length > 512) return '服务器地址最多 512 个字符。'
  if (!validOrigin(url)) return '请输入有效的 HTTP 或 HTTPS 地址，可包含端口，请勿附带账号、路径、查询参数或片段。'
  const prefix = draft.api_prefix.trim()
  if (prefix.length > 2048) return 'API 前缀最多 2048 个字符。'
  if (!/^\/(?:[a-zA-Z0-9._~-]+(?:\/[a-zA-Z0-9._~-]+)*\/?)?$/.test(prefix) ||
    prefix.split('/').some(part => part === '.' || part === '..')) {
    return '前缀须以 / 开头，各段由英文字母、数字或 . _ ~ - 组成，不能包含空段、单点或双点路径。'
  }
  return { url: url.replace(/\/$/, ''), api_prefix: prefix.replace(/\/$/, '') || '/' }
}

export function sameServer(saved: ServerConfig | undefined, value: ServerConfig) {
  if (!saved || saved.api_prefix !== value.api_prefix) return false
  if (saved.url === value.url) return true
  return !!value.url && validOrigin(saved.url) && new URL(saved.url).origin === new URL(value.url).origin
}

export function externalBase(server: ServerConfig) {
  return server.url
    ? new URL(server.url).origin + (server.api_prefix === '/' ? '' : server.api_prefix) + '/v1/external'
    : '前台当前 API 地址 + /v1/external'
}

export default function ServerFields({ draft, value, update }: {
  draft: ServerConfig
  value: ServerConfig | string
  update: (config: ServerConfig) => void
}) {
  const automatic = !draft.url.trim()
  return <section className="panel server-settings">
    <h2><Server />服务器地址</h2>
    <p>前台「API 管理」会用此地址生成调用示例，并将调试请求和 API Key 发送到这里。请填写可信的对外地址。</p>
    <div className="server-fields">
      <div className="field">
        <label htmlFor="server-url">服务器地址（选填）</label>
        <input id="server-url" value={draft.url} inputMode="url" autoComplete="off" autoCapitalize="none"
          spellCheck={false} placeholder="https://api.example.com:8443" aria-describedby="server-url-hint"
          onChange={event => update({ ...draft, url: event.target.value })} />
        <small id="server-url-hint">填写协议和主机，可指定端口。留空时自动沿用前台当前 API 地址。</small>
      </div>
      <div className="field" id="server-prefix" tabIndex={-1}>
        <label htmlFor="server-api-prefix">API 前缀</label>
        <input id="server-api-prefix" value={automatic ? automaticServer.api_prefix : draft.api_prefix}
          disabled={automatic} autoComplete="off" autoCapitalize="none" spellCheck={false}
          placeholder="/api" aria-describedby="server-prefix-hint"
          onChange={event => update({ ...draft, api_prefix: event.target.value })} />
        <small id="server-prefix-hint">默认使用 /api。直连服务填 /，通过网关时可填 /gateway/api。</small>
      </div>
      {typeof value === 'string' ? <Message>{value}</Message> :
        <div className="hint server-preview">
          <strong>外部 API 基础地址{automatic && '（自动）'}</strong>
          <code>{externalBase(value)}</code>
        </div>}
    </div>
  </section>
}
