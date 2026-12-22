import type { DebugEndpoint } from '@/api/apiDebug'
import { displayKey, type KeyCatalog } from '@/api/apiManagement'
import Select, { type SelectOption } from '@/components/Select'
import { operationsFor } from './operations'

export function debugKeyOptions(catalog: KeyCatalog, endpoint: DebugEndpoint): SelectOption[] {
  if (!catalog.can_manage) return []
  return catalog.keys.map(key => {
    const reason = !key.issuer_valid ? '已失效' : !key.enabled ? '已停用'
      : !key.has_secret ? '需手动输入' : !key.can_reveal ? '仅创建者可选'
      : !operationsFor(catalog.apps, key, endpoint).length ? '无此接口权限' : ''
    return {
      value: key.id,
      label: key.name + ' · ' + displayKey(key.masked_key) + (reason ? '（' + reason + '）' : ''),
      disabled: !!reason,
    }
  })
}

export default function DebugIdentity({ options, keyId, secret, busy, crossOrigin, onSelect, onInput }: {
  options: SelectOption[]
  keyId: string | null
  secret: string
  busy: boolean
  crossOrigin: boolean
  onSelect: (id: string | null) => void
  onInput: (value: string) => void
}) {
  const manual = keyId === null
  return <div className="api-input">
    <div className="api-query-label">
      <label htmlFor={manual ? 'debug-secret' : 'debug-key'}>API Key <em>*</em></label>
      {!!options.length && <button type="button" className="api-text-button" disabled={busy}
        onClick={() => onSelect(manual ? '' : null)}>{manual ? '选择密钥' : '手动输入'}</button>}
    </div>
    {manual
      ? <input type="password" id="debug-secret" autoComplete="new-password" spellCheck={false} disabled={busy}
          value={secret} onChange={event => onInput(event.target.value)} placeholder="输入完整的 API Key" />
      : <Select id="debug-key" aria-label="API Key" value={keyId} options={options} disabled={busy}
          placeholder="请选择 API Key" onChange={onSelect} />}
    <small>{manual ? '密钥仅在本页使用，离开页面后清除。' : '发送请求时自动使用所选密钥。'}
      {crossOrigin && '当前目标为跨域地址。'}</small>
  </div>
}
