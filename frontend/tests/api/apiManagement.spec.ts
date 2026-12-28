import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import {
  apiKeys, apiResponseMode, apiResponseOptions, apiScopes, displayKey, documentationBaseURL, keyAppIDs, keyInputError, matchesKey,
  sameAppScopes, sameGrants, sameResponseMode, scopesForApp, type ApiKey, type KeyInput,
} from '@/api/apiManagement'
import { api } from '@/api/client'
import { migrateLegacyStartNodeFields } from '@/api/workflow'
import { getCurrentPage, matchesNavigation, pages } from '@/layouts/navigation'

const app = { id: '1700000000000000123', mode: 'workflow', name: '助手' }
const input = { name: '官网', app_ids: [app.id], scopes: ['agents:run', 'agents:read'], enabled: true }
const secondID = '9223372036854775807'
const perAgent = {
  ...input, all_apps: false, app_ids: [], scopes: [],
  app_scopes: { [app.id]: ['agents:read', 'agents:run'], [secondID]: ['runs:read'] },
}
const row: ApiKey = {
  ...input, id: '81', revision: 3, masked_key: 'flq_test••••demo', issuer_valid: true,
  created_at: '2026-01-01T00:00:00Z', last_used_at: null,
}
const sampleSecret = 'flq_test9_A-' + 'x'.repeat(31) + 'demo'
const revealable: ApiKey = { ...row, masked_key: 'flq_test9_A-…', has_secret: true, can_reveal: true }
const apiPath = '/v1/workspace/21/api-keys'
const client = apiKeys('21')
const external = 'https://gateway.example.com:8443/team/api/v1/external'

test('API 管理独立分组，密钥和文档深链分别选中对应入口', () => {
  assert.deepEqual(pages.map(page => page.group).filter(Boolean), ['开发', 'API 管理', '团队'])
  const start = pages.findIndex(page => page.group === 'API 管理')
  const end = pages.findIndex(page => page.group === '团队')
  assert.deepEqual(pages.slice(start, end).map(page => page.to), ['/api-management', '/api-management/docs'])
  for (const suffix of ['', '/']) {
    const title = (path: string) => pages.find(page => page.to === getCurrentPage(path + suffix))?.title
    assert.equal(title('/api-management'), 'API Keys')
    assert.equal(title('/api-management/docs'), '文档与调试')
  }
})

test('全局搜索按标题和别名查找 API 管理的两个入口', () => {
  const search = (query: string) => pages.filter(item => matchesNavigation(item, query)).map(item => item.to)
  assert.deepEqual(search('API管理'), ['/api-management', '/api-management/docs'])
  for (const term of ['API Key', 'apikey', '密钥']) assert.deepEqual(search(term), ['/api-management'])
  for (const term of ['API文档', '请求文档', '调试', 'api 请求文档']) {
    assert.deepEqual(search(term), ['/api-management/docs'])
  }
  assert.deepEqual(search('skills'), ['/skills'])
})

test('文档优先使用后台配置，仅在未配置时根据前台 API 地址生成示例', () => {
  const origin = 'https://app.example.com'
  assert.equal(documentationBaseURL(external, origin, '/api'), external)
  const direct = 'http://[::1]:8080/v1/external'
  assert.equal(documentationBaseURL(direct, origin, '/api'), direct)
  assert.equal(documentationBaseURL(undefined, origin, '/api/'), origin + '/api/v1/external')
  assert.equal(documentationBaseURL('', origin, '/'), origin + '/v1/external')
  assert.equal(documentationBaseURL('', origin, 'https://proxy.example.com/gw/'), 'https://proxy.example.com/gw/v1/external')
  for (const invalid of ['//other.example.com', 'ftp://example.com', 'https://user@example.com',
    origin + '/$HOME', origin + '/api?query=', origin + '/api#']) {
    assert.equal(documentationBaseURL(invalid + '/v1/external', origin), '')
  }
})

test('创建和编辑按 Unicode 字符数限制名称，授权全部智能体仍需显式选择接口', () => {
  assert.equal(keyInputError({ ...input, name: ' ' + '📝'.repeat(64) + ' ' }), '')
  for (const name of [' ', '📝'.repeat(65), '网页\t助手']) assert.match(keyInputError({ ...input, name }), /名称/)
  assert.match(keyInputError({ ...input, scopes: [] }), /接口权限/)
  assert.match(keyInputError({ ...input, app_ids: [] }), /智能体/)
  const all = { ...input, all_apps: true, app_ids: [] }
  assert.equal(keyInputError(all), '')
  assert.match(keyInputError({ ...all, scopes: [] }), /接口权限/)
  assert.match(keyInputError({ ...all, scopes: ['agents:run', 'agents:run'] }), /接口权限/)
  assert.match(keyInputError({ ...all, scopes: ['unknown'] }), /接口权限/)
})

test('全量授权兼容空发布目录，旧 Key 缺省 all_apps 等同于限定指定智能体', async t => {
  const all = { ...row, id: '82', all_apps: true, app_ids: [] }
  const limited = { ...row, id: '83', all_apps: false }
  const data = { can_manage: true, keys: [row, all, limited], apps: [] }
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data } }))
  const catalog = await client.list(new AbortController().signal)
  assert.deepEqual(catalog.keys, data.keys)
  assert.deepEqual(catalog.apps, [])
})

test('按智能体分配接口权限保留长 ID 和行归属，兼容原有全部与指定智能体授权', async t => {
  const key = { ...row, ...perAgent }
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data: { can_manage: true, keys: [key], apps: [app] } } }))
  const [saved] = (await client.list(new AbortController().signal)).keys
  assert.deepEqual(saved, key)
  assert.equal(keyInputError(saved), '')
  assert.deepEqual(keyAppIDs(saved), [app.id, secondID])
  assert.deepEqual(scopesForApp(saved, app.id), ['agents:read', 'agents:run'])
  assert.deepEqual(scopesForApp(saved, secondID), ['runs:read'])
  assert.deepEqual(scopesForApp(saved, '1'), [])
  assert.deepEqual(scopesForApp(saved, 'constructor'), [])
  assert.deepEqual(keyAppIDs(row), [app.id])
  assert.deepEqual(scopesForApp(row, app.id), input.scopes)
  assert.deepEqual(scopesForApp(row, secondID), [])
  const all = { ...input, all_apps: true, app_ids: [] }
  assert.deepEqual(keyAppIDs(all), [])
  assert.deepEqual(scopesForApp(all, secondID), input.scopes)
  assert.deepEqual(scopesForApp(all, ''), [])
})

test('逐行授权禁止空映射、非法 ID、无效权限和混用旧字段，异常列表与写入均被拒绝', async t => {
  const signal = new AbortController().signal
  let key: ApiKey = row
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data: { can_manage: true, keys: [key] } } }))
  const post = t.mock.method(api, 'post', () => assert.fail('无效授权不得创建'))
  const put = t.mock.method(api, 'put', () => assert.fail('无效授权不得更新'))
  for (const change of [
    { all_apps: true }, { all_apps: undefined }, { all_apps: 0 }, { app_ids: [app.id] }, { app_ids: null },
    { scopes: ['agents:read'] }, { scopes: undefined }, { app_scopes: null }, { app_scopes: {} },
    { app_scopes: [] }, { app_scopes: 'agents:run' }, { app_scopes: Object.create(perAgent.app_scopes) },
    ...['', '0', '01', '-1', '9223372036854775808', '__proto__'].map(id => ({
      app_scopes: { ...perAgent.app_scopes, [id]: ['agents:run'] },
    })),
    ...[[], null, 'agents:run', [1], ['unknown'], ['agents:run', 'agents:run']].map(grants => ({
      app_scopes: { ...perAgent.app_scopes, [app.id]: grants },
    })),
  ]) {
    key = { ...row, ...perAgent, ...change } as ApiKey
    assert.ok(keyInputError(key))
    await assert.rejects(client.create(key), /智能体/)
    await assert.rejects(client.update(row, key), /智能体/)
    await assert.rejects(client.list(signal), /核对/)
  }
  assert.equal(post.mock.callCount(), 0)
  assert.equal(put.mock.callCount(), 0)
})

test('拒绝不明确或矛盾的授权，既不发起写入也不接受异常的列表回执', async t => {
  const signal = new AbortController().signal
  let key: ApiKey = row
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data: { can_manage: true, keys: [key], apps: [] } } }))
  const post = t.mock.method(api, 'post', () => assert.fail('无效授权不得创建'))
  const put = t.mock.method(api, 'put', () => assert.fail('无效授权不得更新'))
  for (const change of [
    { app_ids: [] }, { all_apps: false, app_ids: [] }, { all_apps: true },
    { all_apps: true, app_ids: undefined }, { all_apps: true, app_ids: null },
    { all_apps: 'true', app_ids: [] }, { all_apps: 1, app_ids: [] }, { all_apps: null },
    { app_ids: [app.id, app.id] }, { app_ids: [''] }, { app_ids: ['0'] }, { app_ids: ['01'] },
    { app_ids: ['9223372036854775808'] }, { app_ids: [12] },
  ]) {
    key = { ...row, ...change } as ApiKey
    assert.match(keyInputError(key), /智能体/)
    await assert.rejects(client.create(key), /智能体/)
    await assert.rejects(client.update(row, key), /智能体/)
    await assert.rejects(client.list(signal), /核对/)
  }
  key = { ...row, all_apps: true, app_ids: [], enabled: undefined } as unknown as ApiKey
  await assert.rejects(client.create(key), /核对/)
  await assert.rejects(client.update(row, key), /核对/)
  await assert.rejects(client.list(signal), /核对/)
  assert.equal(post.mock.callCount(), 0)
  assert.equal(put.mock.callCount(), 0)
})

test('工作空间 Key 列表保持长 ID 和失效状态，普通成员只能读取应用信息和文档地址', async t => {
  const signal = new AbortController().signal
  const key = { ...row, issuer_valid: false }
  const data = { can_manage: true, keys: [key], apps: [app], external_api_base_url: external }
  t.mock.method(api, 'get', async (path: string, opts: { signal: AbortSignal }) => {
    assert.equal(path, apiPath)
    assert.equal(opts.signal, signal)
    return { data: { status: 0, data } }
  })
  assert.deepEqual(await client.list(signal), data)
  data.can_manage = false
  assert.deepEqual(await client.list(signal), { ...data, keys: [] })
  data.can_manage = true
  key.masked_key = 'flq_' + 'x'.repeat(43)
  await assert.rejects(client.list(signal), /核对/)
  key.masked_key = row.masked_key
  Object.assign(key, { secret: 'unexpected' })
  await assert.rejects(client.list(signal), /核对/)
})

test('新旧 Key 仅展示前缀，核对完整格式、全部可见前缀及旧版掩码的后四位', () => {
  assert.equal(displayKey(revealable.masked_key), 'flq_test9_A-****')
  assert.equal(displayKey('flq_test…'), 'flq_test****')
  assert.equal(displayKey(row.masked_key), 'flq_test****')
  for (const mask of [revealable.masked_key, 'flq_test…', row.masked_key]) {
    assert.ok(matchesKey(sampleSecret, mask))
    for (const invalid of ['', mask, ' ' + sampleSecret, sampleSecret + ' ', sampleSecret.slice(1),
      sampleSecret.replace('test', 'Test'), sampleSecret.replace('x', '+'), 1, null]) {
      assert.equal(matchesKey(invalid as string, mask), false)
    }
  }
  assert.equal(matchesKey(sampleSecret.replace('9_A-', '1234'), revealable.masked_key), false)
  assert.equal(matchesKey(sampleSecret.replace('demo', 'fake'), row.masked_key), false)
  for (const invalid of [sampleSecret, '', 'flq_…', 'flq_test9…', 'flq_test...', 'flq_test••••', 'flq_test••••demo…',
    'flq_test9_A-••••demo', 'flq_te$t…', null]) {
    assert.equal(displayKey(invalid as string), '')
    assert.equal(matchesKey(sampleSecret, invalid as string), false)
  }
})

test('列表和写入回执拒绝私密字段、无效掩码与非布尔查看标记，兼容旧版本缺省标记', async t => {
  const signal = new AbortController().signal
  let key = revealable
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data: { can_manage: true, keys: [key, row] } } }))
  t.mock.method(api, 'post', async () => ({ data: { status: 0, data: { key: { ...key, revision: 1 }, secret: sampleSecret } } }))
  t.mock.method(api, 'put', async () => ({ data: { status: 0, data: { ...key, revision: key.revision + 1 } } }))
  assert.deepEqual((await client.list(signal)).keys, [revealable, row])
  assert.equal((await client.update(revealable, input)).can_reveal, true)
  key = { ...row, masked_key: 'flq_test…' }
  assert.equal((await client.update(row, input)).masked_key, 'flq_test…')
  key = { ...revealable, masked_key: 'flq_test1234…' }
  await assert.rejects(client.update(revealable, input), /核对/)
  for (const invalid of [
    { secret: sampleSecret }, { ciphertext: 'unexpected' }, { secret_ciphertext: 'unexpected' },
    { encrypted_secret: 'unexpected' }, { digest: 'unexpected' }, { masked_key: sampleSecret }, { masked_key: 'flq_…' },
    { has_secret: 'false' }, { has_secret: null }, { can_reveal: 1 }, { can_reveal: null },
  ]) {
    key = { ...revealable, ...invalid } as ApiKey
    await assert.rejects(client.list(signal), /核对/)
    await assert.rejects(client.create(input), /核对/)
    await assert.rejects(client.update(revealable, input), /核对/)
  }
})

test('查看 Key 仅提交所在空间、ID 与版本，停用可查，取回的明文不进入列表行', async t => {
  const signal = new AbortController().signal
  const key = { ...revealable, enabled: false }
  const data = { id: key.id, revision: key.revision, secret: sampleSecret }
  const post = t.mock.method(api, 'post', async (path: string, body: unknown, opts: {
    signal: AbortSignal; skipSuccessToast: boolean; skipErrorToast: boolean
  }) => {
    assert.equal(path, apiPath + '/' + key.id + '/reveal')
    assert.deepEqual(body, { revision: key.revision })
    assert.equal(opts.signal, signal)
    assert.ok(opts.skipSuccessToast && opts.skipErrorToast)
    return { data: { status: 0, data } }
  })
  assert.equal(await client.reveal(key, signal), sampleSecret)
  assert.deepEqual(key, { ...revealable, enabled: false })
  for (const invalid of [row, { ...key, has_secret: false }, { ...key, can_reveal: false }, { ...key, issuer_valid: false },
    { ...key, can_reveal: undefined }, { ...key, has_secret: undefined }, { ...key, revision: 0 }, { ...key, id: '' }]) {
    await assert.rejects(client.reveal(invalid, signal))
  }
  assert.equal(post.mock.callCount(), 1)
})

test('拒绝错误 ID、版本、掩码、密钥或业务状态，取消后不再返回查看结果', async t => {
  const controller = new AbortController()
  const valid = { id: revealable.id, revision: revealable.revision, secret: sampleSecret }
  let data: unknown = valid
  let status = 0
  const post = t.mock.method(api, 'post', async () => ({ data: { status, data } }))
  for (const change of [
    { id: '82' }, { id: 81 }, { revision: 4 }, { revision: '3' }, { secret: sampleSecret.replace('9_A-', '1234') },
    { secret: revealable.masked_key }, { secret: sampleSecret + ' ' }, { secret: undefined },
  ]) {
    data = { ...valid, ...change }
    await assert.rejects(client.reveal(revealable, controller.signal), /核对/)
  }
  data = null
  await assert.rejects(client.reveal(revealable, controller.signal), /核对/)
  data = valid
  status = 1
  await assert.rejects(client.reveal(revealable, controller.signal), /核对/)
  status = 0
  const pending = client.reveal(revealable, controller.signal)
  controller.abort()
  await assert.rejects(pending, { name: 'AbortError' })
  const count = post.mock.callCount()
  await assert.rejects(client.reveal(revealable, controller.signal), { name: 'AbortError' })
  assert.equal(post.mock.callCount(), count)
})

test('已发布工作流只保留字段定义和默认值标记，拒绝异常类型、重名及内置字段', async t => {
  const signal = new AbortController().signal
  const field = { name: '行业', type: 'string', required: false, has_default: true }
  const agent = { ...app, input_fields: [{ ...field, value: 'private' }] }
  const data = { can_manage: false, apps: [agent], keys: [] }
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data } }))
  const catalog = await client.list(signal)
  assert.deepEqual(catalog.apps[0].input_fields, [field])
  const file = { name: 'cover', type: 'file', required: false, accepts_images: true }
  const files = { name: 'reports', type: 'array[file]', required: false, accepts_files: true }
  Object.assign(agent, { input_fields: [field, { ...file, value: 'private' }, files] })
  assert.deepEqual((await client.list(signal)).apps[0].input_fields, [field, file, files])
  for (const fields of [
    null, {}, [null], [field, field], [{ ...field, type: 'any' }], [{ ...field, required: 0 }],
    [{ ...field, has_default: 'false' }], [{ ...file, required: true }], [{ ...file, has_default: true }],
    [{ ...file, accepts_files: 1 }], ...['', ' ', 'bad\nname', 'text', 'conversation_id'].map(name => [{ ...field, name }]),
  ]) {
    Object.assign(agent, { input_fields: fields })
    await assert.rejects(client.list(signal), /核对/)
  }
  Object.assign(agent, { mode: 'harness', input_fields: [field] })
  await assert.rejects(client.list(signal), /核对/)
})

test('发布目录兼容缺省同步与显式 false，拒绝流式异步共存或非布尔值', async t => {
  const signal = new AbortController().signal
  const agents = [
    app, { ...app, id: '2', stream: false, async: false }, { ...app, id: '3', mode: 'harness', stream: true },
    { ...app, id: '4', async: true }, { ...app, id: '5', mode: 'harness', stream: false, async: true },
    { ...app, id: '6', mode: 'harness', stream: true, include_steps: true },
    { ...app, id: '7', mode: 'harness', include_steps: false },
  ]
  const data = { can_manage: true, apps: agents, keys: [] }
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data } }))
  assert.deepEqual((await client.list(signal)).apps, agents)
  for (const flags of [{ stream: 'false' }, { async: null }, { async: 1 }, { async: true, stream: true },
    { include_steps: true }, { mode: 'harness', include_steps: null }, { mode: 'harness', include_steps: 'false' }]) {
    agents[2] = { ...app, id: '3', ...flags }
    await assert.rejects(client.list(signal), /核对/)
  }
})

test('编排切换响应方式时总是成对更新标记，旧开始节点和保存回执可区分同步、异步、SSE', () => {
  assert.equal(apiScopes.find(scope => scope.value === 'runs:read')?.label, '查询本 Key 的运行记录')
  assert.deepEqual(apiResponseOptions.map(option => option.label), ['非流式 · 同步', '非流式 · 异步', '流式 · SSE'])
  assert.equal(apiResponseMode({}).value, 'sync')
  assert.equal(sameResponseMode({}, { stream: false, async: false }), true)
  for (const { value, flags } of apiResponseOptions) {
    assert.deepEqual(flags, { stream: value === 'sse', async: value === 'async' })
    const node = { id: 's', name: '开始', slug: 'start', description: '', ...flags }
    const [saved] = migrateLegacyStartNodeFields({ nodes: [node], edges: [] }).nodes
    assert.equal(apiResponseMode(saved).value, value)
    assert.equal(sameResponseMode(undefined, saved), value === 'sync')
    for (const next of apiResponseOptions) {
      const draft = { ...node, ...next.flags }
      assert.equal(apiResponseMode(draft).value, next.value)
      assert.equal(sameResponseMode(saved, draft), value === next.value)
    }
  }
})

test('创建只提交名称、权限、智能体和状态，创建弹窗只接收符合掩码的完整密钥', async t => {
  const key = { ...revealable, revision: 1 }
  const data = { key, secret: sampleSecret }
  t.mock.method(api, 'post', async (path: string, body: unknown) => {
    assert.equal(path, apiPath)
    assert.deepEqual(body, input)
    return { data: { status: 0, data } }
  })
  assert.deepEqual(await client.create({ ...revealable, name: ' 官网 ' }), data)
  for (const invalid of ['', key.masked_key, sampleSecret.slice(0, -1), sampleSecret.replace('9_A-', '1234')]) {
    data.secret = invalid
    await assert.rejects(client.create(input), /核对/)
  }
})

test('创建全部授权时只发送显式标记和空 ID 数组，回执必须确认相同授权范围', async t => {
  const all: KeyInput = { ...input, all_apps: true, app_ids: [] }
  const saved: ApiKey = { ...row, ...all, revision: 1 }
  let key = saved
  t.mock.method(api, 'post', async (path: string, body: unknown) => {
    assert.equal(path, apiPath)
    assert.deepEqual(body, all)
    return { data: { status: 0, data: { key, secret: sampleSecret } } }
  })
  assert.deepEqual((await client.create({ ...saved, name: ' 官网 ' })).key, saved)
  for (const invalid of [{ ...saved, all_apps: undefined }, { ...saved, all_apps: false }, { ...saved, app_ids: [app.id] }, row]) {
    key = invalid
    await assert.rejects(client.create(all), /核对/)
  }
})

test('逐行授权提交和停用保留每个智能体的权限，回执允许乱序但拒绝调换、缺失和新增行', async t => {
  const reordered = { [secondID]: ['runs:read'], [app.id]: ['agents:run', 'agents:read'] }
  const expected = { ...row, ...perAgent, app_scopes: reordered }
  let response: ApiKey = expected
  let body: KeyInput = perAgent
  t.mock.method(api, 'post', async (path: string, data: unknown) => {
    assert.equal(path, apiPath)
    assert.deepEqual(data, perAgent)
    return { data: { status: 0, data: { key: { ...response, revision: 1 }, secret: sampleSecret } } }
  })
  t.mock.method(api, 'put', async (path: string, data: unknown) => {
    assert.equal(path, apiPath + '/' + row.id)
    assert.deepEqual(data, { ...body, revision: row.revision })
    return { data: { status: 0, data: { ...response, revision: row.revision + 1 } } }
  })
  assert.equal(sameAppScopes(reordered, perAgent.app_scopes), true)
  assert.deepEqual((await client.create({ ...row, ...perAgent })).key.app_scopes, reordered)
  assert.deepEqual((await client.update(row, perAgent)).app_scopes, reordered)
  for (const app_scopes of [
    { [app.id]: reordered[secondID], [secondID]: reordered[app.id] },
    { [app.id]: reordered[app.id] },
    { ...reordered, '5': ['agents:read'] },
    { ...reordered, [secondID]: ['agents:run', 'runs:read'] },
    undefined,
  ]) {
    assert.equal(sameAppScopes(perAgent.app_scopes, app_scopes), false)
    response = app_scopes ? { ...expected, app_scopes } : row
    await assert.rejects(client.create(perAgent), /核对/)
    await assert.rejects(client.update(row, perAgent), /核对/)
  }
  body = { ...perAgent, enabled: false }
  response = { ...expected, enabled: false }
  assert.equal((await client.update(expected, { ...row, ...body })).enabled, false)
  body = input
  response = row
  assert.equal((await client.update(expected, input)).app_scopes, undefined)
})

test('全量 Key 停用、启用和切换指定授权时保留版本及明确范围，拒绝意外升为全量', async t => {
  const all: KeyInput = { ...input, all_apps: true, app_ids: [] }
  let current = row
  let expected: KeyInput = all
  let response: ApiKey = { ...row, ...all, revision: row.revision + 1 }
  t.mock.method(api, 'put', async (path: string, body: unknown) => {
    assert.equal(path, apiPath + '/' + current.id)
    assert.deepEqual(body, { ...expected, revision: current.revision })
    return { data: { status: 0, data: response } }
  })
  current = await client.update(current, all)
  for (const enabled of [false, true]) {
    expected = { ...all, enabled }
    response = { ...current, ...expected, revision: current.revision + 1 }
    current = await client.update(current, { ...current, enabled })
    assert.equal(current.all_apps, true)
    assert.deepEqual(current.app_ids, [])
  }
  expected = { ...input, all_apps: false }
  response = { ...current, revision: current.revision + 1 }
  await assert.rejects(client.update(current, expected), /核对/)
  response = { ...row, revision: current.revision + 1 }
  current = await client.update(current, expected)
  assert.equal(current.all_apps, undefined)
  assert.deepEqual(current.app_ids, [app.id])
  expected = input
  response = { ...current, all_apps: false, revision: current.revision + 1 }
  assert.equal((await client.update(current, input)).all_apps, false)
})

test('更新保留停用状态和版本，拒绝不匹配的 Key、过期版本和未确认的授权变更', async t => {
  const edited = { ...input, enabled: false, scopes: ['agents:read'] }
  const saved = { ...row, ...edited, revision: 4 }
  let data = saved
  t.mock.method(api, 'put', async (path: string, body: unknown) => {
    assert.equal(path, apiPath + '/81')
    assert.deepEqual(body, { ...edited, revision: row.revision })
    return { data: { status: 0, data } }
  })
  const update = () => client.update(row, { ...row, ...edited })
  assert.deepEqual(await update(), saved)
  for (const invalid of [{ id: '18' }, { revision: 3 }, { enabled: true }, { app_ids: ['12'] }, { scopes: input.scopes }]) {
    data = { ...saved, ...invalid }
    await assert.rejects(update(), /核对/)
  }
  assert.equal(sameGrants(['1', '2'], ['2', '1']), true)
  assert.equal(sameGrants(['1', '2'], ['2', '2']), false)
})

test('删除密钥携带当前版本，业务失败不可标为成功', async t => {
  let status = 1
  t.mock.method(api, 'delete', async (path: string, opts: { params: object }) => {
    assert.equal(path, apiPath + '/81')
    assert.deepEqual(opts.params, { revision: 3 })
    return { data: { status } }
  })
  await assert.rejects(client.revoke(row), /核对/)
  status = 0
  await client.revoke(row)
})
