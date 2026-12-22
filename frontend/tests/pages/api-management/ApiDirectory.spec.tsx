import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { StaticRouter } from 'react-router-dom/server'
import ApiDirectory, { DirectoryGroups } from '@/pages/api-management/ApiDirectory'
import { operations } from '@/pages/api-management/operations'

test('接口目录按用途分组，始终列出全部接口并标记当前项', () => {
  const html = renderToStaticMarkup(<StaticRouter location="/api-management/docs">
    <ApiDirectory id="decide" busy={false} select={() => {}} reload={() => {}} />
  </StaticRouter>)
  assert.match(html, /aria-label="搜索接口"/)
  assert.match(html, /aria-label="刷新 API 管理"/)
  assert.match(html, /href="\/api-management"/)
  assert.doesNotMatch(html, /按 Key|不限 Key|combobox/)
  assert.equal(html.match(/aria-expanded="true"/g)?.length, 2)
  assert.equal(html.match(/aria-pressed="/g)?.length, operations.length)
  assert.equal(html.match(/aria-pressed="true"/g)?.length, 1)
  assert.match(html, /智能体<small.*调用智能体.*列出智能体.*运行与审批<small.*查询运行记录.*aria-pressed="true".*POST.*提交审批决定/)
})

test('目录搜索匹配方法、路径、权限及标题，只展示包含结果的分组', () => {
  function search(value: string) {
    return renderToStaticMarkup(<DirectoryGroups id="run" search={value} collapsed={[]}
      busy={false} select={() => {}} toggle={() => {}} />)
  }
  const get = search(' get ')
  assert.match(get, /列出智能体.*查询运行记录/)
  assert.doesNotMatch(get, /调用智能体|提交审批决定/)
  for (const query of ['提交审批', '/approvals/', 'RUNS:APPROVE', 'decide']) {
    const html = search(query)
    assert.equal(html.match(/aria-expanded="true"/g)?.length, 1)
    assert.match(html, /运行与审批.*提交审批决定/)
    assert.doesNotMatch(html, /智能体|查询运行记录/)
  }
  assert.match(search('运行与审批'), /查询运行记录.*提交审批决定/)
  const missing = search('missing-endpoint')
  assert.match(missing, /role="status">没有匹配的接口/)
  assert.doesNotMatch(missing, /<button/)
})

test('目录折叠仅隐藏当前分组，调试期间禁止切换接口且保留查看分组的能力', () => {
  const html = renderToStaticMarkup(<DirectoryGroups id="result" search="" collapsed={['智能体']}
    busy select={() => {}} toggle={() => {}} />)
  const panel = html.match(/aria-expanded="false" aria-controls="([^"]+)"/)?.[1]
  assert.ok(panel && html.includes('<div id="' + panel + '" hidden="">'))
  assert.match(html, /aria-expanded="true"[^>]*>.*运行与审批/)
  assert.equal(html.match(/aria-pressed="(?:true|false)" disabled/g)?.length, operations.length)
  assert.doesNotMatch(html, /<button[^>]*aria-expanded[^>]*disabled/)
})
