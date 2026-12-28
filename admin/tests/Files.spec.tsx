import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { ManagedFile } from '../src/api'
import { fileListParams, FileRow } from '../src/Files'

const file: ManagedFile = {
  id: '1900000000000000001', name: '资料.pdf', extension: 'pdf', file_size: 2048,
  workspace_id: '1900000000000000002', workspace_name: '设计组', user_id: '3', user_name: '小郑',
  created_at: '2026-02-12T08:30:00Z', archived: false,
}

function row(changes: Partial<ManagedFile>) {
  return renderToStaticMarkup(<table><tbody><FileRow file={{ ...file, ...changes }} act={() => assert.fail()} /></tbody></table>)
}

test('文件类型与格式、工作空间、关键词可同时筛选，默认及已归档查询省略 type', () => {
  const query = {
    workspace: { id: file.workspace_id, name: file.workspace_name },
    keyword: '资料 & 设计', type: '', extension: 'pdf', archived: false, page: 2,
  }
  assert.equal(fileListParams(query).has('type'), false)
  for (const type of ['datasets', 'image', 'document', 'file']) {
    assert.deepEqual(Object.fromEntries(fileListParams({ ...query, type })), {
      page: '2', per_page: '20', archived: 'false', workspace_id: file.workspace_id,
      keyword: query.keyword, extension: 'pdf', type,
    })
    const archived = fileListParams({ ...query, archived: true, type })
    assert.equal(archived.has('type'), false)
    assert.equal(archived.get('archived'), 'true')
    assert.equal(archived.get('extension'), 'pdf')
  }
})

test('知识库和旧版无类型文件保留下载、重命名、归档，已归档只允许恢复', () => {
  for (const type of ['datasets', undefined] as const) {
    const available = row({ type })
    assert.match(available, /data-label="类型".*datasets.*知识库文件/s)
    for (const action of ['下载', '重命名', '归档']) assert.ok(available.includes('aria-label="' + action + '"'))
    assert.doesNotMatch(available, /只读|恢复/)
    const archived = row({ type, archived: true })
    assert.match(archived, /aria-label="恢复"/)
    assert.doesNotMatch(archived, /下载|重命名|归档/)
  }
})

test('对话图片和文档展示类型、来源、关联状态和到期时间，仅呈现元数据', () => {
  const chat = { id: 'chat_1900000000000000003', expires_at: '2026-03-12T08:30:00Z' }
  const pending = row({ ...chat, type: 'image', origin: 'debug', status: 'pending', name: '图片.png', extension: 'png' })
  const bound = row({ ...chat, type: 'document', origin: 'plaza', status: 'bound', name: '<资料>.pdf' })
  const external = row({ ...chat, type: 'image', origin: 'api', status: 'bound', user_name: 'API Key', user_id: '' })
  assert.match(pending, /data-label="类型".*image.*对话图片.*调试.*待关联/s)
  assert.match(bound, /&lt;资料&gt;.*document.*对话文档.*广场.*已关联/s)
  assert.match(external, /API Key.*外部 API/s)
  for (const html of [pending, bound, external]) {
    assert.match(html, /只读.*2026-03-12T08:30:00Z.*到期/s)
    assert.doesNotMatch(html, /<button|<a |<img|下载|重命名|归档|恢复|chat_1900000000000000003/)
  }
  assert.doesNotMatch(row(chat), /<button/)
  assert.doesNotMatch(row({ type: 'image', id: '7', archived: true }), /<button/)
})
