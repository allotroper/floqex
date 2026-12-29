import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { FilePolicy } from '../src/api'
import { ChatAttachmentLimits, fileSettingsInput, ImageRetention } from '../src/FileSettings'
import { accessChanged, imageAccess, ImageAccessFields, scopeError } from '../src/ImageAccess'

const base = { revision: 4, max_file_size_mb: 20, chunk_size_mb: 5, chat_image_retention_days: 30 }
const global: FilePolicy = {
  ...base, chat_images_enabled: false, chat_images_workspaces: [], chat_images_source: 'environment',
}
const ids = ['1900000000000000001', '1900000000000000002']
const scoped: FilePolicy = { ...global, chat_images_enabled: true, chat_images_workspaces: ids }

test('修改图片保留天数或文件大小不接管环境配置，保留版本号', () => {
  const draft = imageAccess(scoped)
  assert.deepEqual(fileSettingsInput(scoped, '20', '5', '7', draft), { ...base, chat_image_retention_days: 7 })
  assert.deepEqual(fileSettingsInput(scoped, '50', '8', '30', draft), { ...base, max_file_size_mb: 50, chunk_size_mb: 8 })
  for (const invalid of ['', '0', '-1', '1.5', 'NaN', 'null', '7e3']) {
    assert.equal(fileSettingsInput(scoped, '20', '5', invalid, draft), undefined)
  }
  const html = renderToStaticMarkup(<ImageRetention days="7" onChange={() => {}} />)
  assert.match(html, /value="7"/)
  assert.match(html, /min="1"/)
  assert.match(html, /step="1"/)
  assert.match(html, /只影响之后发送/)
  assert.match(html, /任务结束后/)
})

test('开关或适用范围变化时成对提交，使用字符串 ID 且不回传配置来源', () => {
  const draft = imageAccess(scoped)
  const input = (value: typeof draft) => fileSettingsInput(scoped, '20', '5', '30', value)
  assert.deepEqual(input({ ...draft, enabled: false }), { ...base, chat_images_enabled: false, chat_images_workspaces: ids })
  assert.deepEqual(input({ ...draft, restricted: false }), { ...base, chat_images_enabled: true, chat_images_workspaces: [] })
  assert.deepEqual(input({ ...draft, spaces: [draft.spaces[0]] }), {
    ...base, chat_images_enabled: true, chat_images_workspaces: [ids[0]],
  })
  const reordered = { ...draft, spaces: [...draft.spaces].reverse() }
  assert.equal(accessChanged(scoped, reordered), false)
  assert.deepEqual(input(reordered), base)
  assert.deepEqual(input(imageAccess({ ...scoped, chat_image_workspace_names: { [ids[1]]: '已更名' } })), base)
  const all = { ...imageAccess(global), enabled: true }
  assert.deepEqual(fileSettingsInput(global, '20', '5', '30', all), {
    ...base, chat_images_enabled: true, chat_images_workspaces: [],
  })
})

test('指定工作空间时空列表和超过 500 个均阻止保存，旧 ID 可以移除', () => {
  const draft = { ...imageAccess(global), restricted: true }
  assert.equal(accessChanged(global, draft), true)
  assert.match(scopeError(draft), /至少选择一个工作空间/)
  assert.equal(fileSettingsInput(global, '20', '5', '30', draft), undefined)
  const spaces = Array.from({ length: 501 }, (_, index) => ({ id: String(index + 1), name: '' }))
  assert.equal(fileSettingsInput(global, '20', '5', '30', { ...draft, spaces }), undefined)
  assert.equal(fileSettingsInput(global, '20', '5', '30', { ...draft, spaces: spaces.slice(1) })?.chat_images_workspaces?.length, 500)
  const html = renderToStaticMarkup(<ImageAccessFields source="environment" draft={imageAccess(scoped)} change={() => {}} />)
  assert.match(html, /沿用环境变量/)
  assert.match(html, /无需重启/)
  assert.match(html, /移除工作空间 1900000000000000001/)
  assert.match(html, /role="switch"/)
  assert.match(html, /模型按需调用工具读取/)
  assert.match(html, /已有附件仍按保留期限清理/)
  const managed = renderToStaticMarkup(<ImageAccessFields source="admin" draft={imageAccess(global)} change={() => {}} />)
  assert.match(managed, /由后台管理/)
  assert.doesNotMatch(managed, /搜索工作空间/)
})

test('刷新时回显空间名称，已删除空间保留可移除的原 ID，保存时不回传名称', () => {
  const response: FilePolicy = {
    ...scoped,
    chat_images_source: 'admin',
    chat_image_workspace_names: { [ids[0]]: '研发团队' },
  }
  const draft = imageAccess(response)
  assert.deepEqual(draft.spaces, [{ id: ids[0], name: '研发团队' }, { id: ids[1], name: '' }])
  const html = renderToStaticMarkup(<ImageAccessFields source="admin" draft={draft} change={() => {}} />)
  assert.match(html, /研发团队/)
  assert.match(html, /移除工作空间 1900000000000000002/)
  assert.equal(imageAccess({ ...response, chat_image_workspace_names: undefined }).spaces[0].name, '')
  assert.deepEqual(fileSettingsInput(response, '20', '5', '30', { ...draft, enabled: false }), {
    ...base, chat_images_enabled: false, chat_images_workspaces: ids,
  })
})

test('对话文件容量独立于知识库上传，单个文件不能超过整轮总量', () => {
  const input = (single: string, total: string) => fileSettingsInput(global, '20', '5', '30', imageAccess(global), single, total)
  assert.deepEqual(input('30', '80')?.file_limits, { max_bytes: 30 * 1048576, max_total_bytes: 80 * 1048576, max_files: 4 })
  assert.equal(input('30', '20'), undefined)
  assert.equal(input('101', '120'), undefined)
  assert.equal(input('0', '12'), undefined)
})

test('附件数量单独保存，调整文件大小时保留已经配置的数量', () => {
  const draft = imageAccess(global)
  assert.deepEqual(fileSettingsInput(global, '20', '5', '30', draft, undefined, undefined, '8')?.file_limits,
    { max_bytes: 20 * 1048576, max_total_bytes: 50 * 1048576, max_files: 8 })
  const current = { ...global, file_limits: { max_bytes: 20 * 1048576, max_total_bytes: 50 * 1048576, max_files: 8 } }
  assert.equal(fileSettingsInput(current, '20', '5', '30', draft, '30', '80')?.file_limits?.max_files, 8)
  for (const count of ['', '0', '21', '3.5', '1e1']) {
    assert.equal(fileSettingsInput(current, '20', '5', '30', draft, '30', '80', count), undefined)
  }
  const noop = () => {}
  const html = renderToStaticMarkup(<ChatAttachmentLimits count="2" single="30" total="80" onCount={noop} onSingle={noop} onTotal={noop} />)
  assert.match(html, /附件数量上限.*id="chat-attachment-count".*max="20".*value="2"/)
  assert.match(html, /每条消息最多 <strong>2 个附件<\/strong>，单个文件最多 <strong>30 MiB<\/strong>，全部附件合计最多 <strong>80 MiB<\/strong>/)
  assert.match(html, /其中图片最多 2 张/)
})
