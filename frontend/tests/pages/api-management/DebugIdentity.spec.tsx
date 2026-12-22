import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { ApiKey, KeyCatalog } from '@/api/apiManagement'
import DebugIdentity, { debugKeyOptions } from '@/pages/api-management/DebugIdentity'

const key: ApiKey = {
  id: '10', name: '调试服务', masked_key: 'flq_demo1234…', revision: 1, created_at: '2026-12-21',
  enabled: true, issuer_valid: true, has_secret: true, can_reveal: true,
  scopes: ['agents:run'], app_ids: ['30'],
}
const catalog: KeyCatalog = {
  can_manage: true, keys: [key],
  apps: [{ id: '30', mode: 'harness', name: '助手' }, { id: '31', mode: 'workflow', name: '流程' }],
}

test('选择项只展示名称和掩码，密钥失效、停用、未保存或无权读取时不可选', () => {
  const keys = [
    key, { ...key, id: '11', issuer_valid: false }, { ...key, id: '12', enabled: false },
    { ...key, id: '13', has_secret: false }, { ...key, id: '14', can_reveal: false },
    { ...key, id: '15', masked_key: 'flq_demo••••abcd', has_secret: undefined, can_reveal: undefined },
  ]
  const options = debugKeyOptions({ ...catalog, keys }, 'run')
  assert.deepEqual(options[0], { value: '10', label: '调试服务 · flq_demo1234****', disabled: false })
  assert.deepEqual(options.filter(option => !option.disabled).map(option => option.value), ['10'])
  for (const [index, reason] of ['已失效', '已停用', '需手动输入', '仅创建者可选', '需手动输入'].entries()) {
    assert.ok(options[index + 1].label.includes(reason))
  }
  assert.doesNotMatch(options[5].label, /abcd/)
  assert.deepEqual(debugKeyOptions({ ...catalog, can_manage: false }, 'run'), [])
})

test('身份验证按当前接口判断密钥可用性，审批不能拼接不同智能体的权限', () => {
  const split = { ...key, app_ids: [], scopes: [], all_apps: false,
    app_scopes: { '30': ['runs:approve'], '31': ['agents:run', 'runs:read'] } }
  const keys = [split, { ...key, id: '11', scopes: ['agents:run', 'runs:approve'] },
    { ...key, id: '12', scopes: ['agents:read'] }]
  const available = (endpoint: Parameters<typeof debugKeyOptions>[1]) =>
    debugKeyOptions({ ...catalog, keys }, endpoint).filter(option => !option.disabled).map(option => option.value)
  assert.deepEqual(available('run'), ['10', '11'])
  assert.deepEqual(available('list'), ['12'])
  assert.deepEqual(available('result'), ['10'])
  assert.deepEqual(available('decide'), ['11'])
  assert.match(debugKeyOptions(catalog, 'result')[0].label, /无此接口权限/)
})

test('手动输入使用密码框，有密钥时可切回选择，空目录时不显示无效入口', () => {
  function manual(source: KeyCatalog) {
    return renderToStaticMarkup(<DebugIdentity options={debugKeyOptions(source, 'run')} keyId={null}
      secret="" busy={false} crossOrigin onSelect={() => {}} onInput={() => {}} />)
  }
  const html = manual(catalog)
  assert.match(html, /type="password".*autocomplete="new-password"/i)
  assert.match(html, /选择密钥/)
  assert.match(html, /跨域地址/)
  assert.doesNotMatch(html, /flq_|调试服务/)
  const empty = manual({ ...catalog, keys: [] })
  assert.match(empty, /输入完整的 API Key/)
  assert.doesNotMatch(empty, /选择密钥|combobox/)
})
