import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { ReleasedApp } from '@/api/workspace'
import PlazaChatMessages from '@/pages/PlazaChatMessages'
import PlazaChatHistory, { DirectoryHistory, RecentConversations, type usePlazaHistory } from '@/pages/PlazaChatHistory'
import { filterReleases, readDirectory, sessionActivity, workspaceReleases } from '@/pages/plazaDirectory'

test('主角色步骤预览展示正文和生成状态，确认回答后才允许复制、链接和加载媒体', () => {
  const render = (stepPreview: boolean) => renderToStaticMarkup(
    <PlazaChatMessages appName="助手" userName="用户" running={stepPreview} messages={[
      { id: 'reply', role: 'assistant', stepPreview, content: '公开正文 [参考](https://example.org) ![图](/example.png)' },
    ]} />,
  )
  const preview = render(true)
  assert.match(preview, /生成中.*公开正文.*参考/s)
  assert.doesNotMatch(preview, /复制回复|<img|href=/)
  const reply = render(false)
  assert.match(reply, /复制回复.*公开正文.*href=.*<img/s)
  assert.doesNotMatch(reply, /生成中/)
})

test('广场只把后台完成的回复标记为未读，切回后清除提醒', () => {
  assert.equal(sessionActivity('running', 'conversation', false), 'unread')
  assert.equal(sessionActivity('unread', 'conversation', false), 'unread')
  assert.equal(sessionActivity('unread', 'conversation', true), 'conversation')
  assert.equal(sessionActivity('running', 'conversation', true), 'conversation')
  assert.equal(sessionActivity('running', 'attention', false), 'attention')
  assert.equal(sessionActivity('running', 'approval', false), 'approval')
  assert.equal(sessionActivity('draft', 'conversation', false), 'conversation')
  assert.equal(sessionActivity('conversation', undefined, false), undefined)
})

test('广场仅保留当前空间每个智能体的首个发布版本，分类可与名称、描述和作者搜索组合', () => {
  const agent: ReleasedApp = { id: 'r1', app_id: '1', workspace_id: 'w', name: 'FAQ 助手', mode: 'workflow', execution_mode: 'harness', creator_name: 'Alex' }
  const workflow: ReleasedApp = { id: 'r2', app_id: '2', workspace_id: 'w', name: '归档', mode: '', description: '整理 FAQ' }
  const rows = workspaceReleases([
    { ...agent, workspace_id: 'other' }, agent, { ...agent, id: 'old' }, { ...agent, app_id: '' }, workflow,
  ], 'w')
  assert.deepEqual(rows, [agent, workflow])
  assert.deepEqual(filterReleases(rows, '  faq '), rows)
  assert.deepEqual(filterReleases(rows, 'faq', 'workflow'), [workflow])
  assert.deepEqual(filterReleases(rows, ' ALEX ', 'harness'), [agent])
  assert.deepEqual(filterReleases(rows, '归档', 'harness'), [])
})

test('广场偏好按键读取并忽略无效 ID，数据损坏或存储不可用时使用空偏好', t => {
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'localStorage', previous)
    else Reflect.deleteProperty(globalThis, 'localStorage')
  })
  const getItem = (key: string) => {
    if (key === 'w1') return JSON.stringify({ last: '2', pins: ['1', null, '1', 3, '2'] })
    if (key === 'w2') return '{"last":7,"pins":"1"}'
    if (key === 'broken') return '{'
    throw new Error('storage unavailable')
  }
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem } })
  assert.deepEqual(readDirectory('w1'), { last: '2', pins: new Set(['1', '2']) })
  for (const key of ['w2', 'broken', 'denied']) {
    assert.deepEqual(readDirectory(key), { last: '', pins: new Set() })
  }
})

const controls = { disabled: false, onOpen: () => assert.fail() }
const conversations = ['甲', '乙', '丙', '丁'].map(id => ({ id, title: '对话' + id, workspace_id: 'w', app_id: 'a' }))
const history: ReturnType<typeof usePlazaHistory> = {
  scope: 'w:a:1', conversations, loading: false, error: '', hasMore: false, loadMore: assert.fail, retry: assert.fail,
}

test('最近对话只显示前三条，历史抽屉显示全部并只标记当前会话', () => {
  const recent = renderToStaticMarkup(<RecentConversations history={history} {...controls} onShowAll={assert.fail} />)
  assert.match(recent, /查看全部.*对话甲.*对话乙.*对话丙/s)
  assert.doesNotMatch(recent, /对话丁/)
  const drawer = renderToStaticMarkup(<PlazaChatHistory history={{ ...history, hasMore: true }} conversationId="丁"
    {...controls} onHide={assert.fail} />)
  assert.match(drawer, /对话甲.*对话乙.*对话丙.*对话丁.*加载更多/s)
  const selected = drawer.match(/<button[^>]*aria-current="true"[^>]*>/g) ?? []
  assert.equal(selected.length, 1)
  assert.match(selected[0], /title="对话丁"/)
})

test('智能体下的历史会话默认展开，最多显示四条并保留较早的当前会话', () => {
  const longer = { ...history, conversations: [...conversations, { ...conversations[0], id: '戊', title: '对话戊' }] }
  const render = (data: typeof history, id = '') => renderToStaticMarkup(
    <DirectoryHistory history={data} conversationId={id} {...controls} onShowAll={assert.fail} />,
  )
  const latest = render(longer)
  assert.match(latest, /<button[^>]*aria-expanded="true"[^>]*>.*历史会话/s)
  assert.match(latest, /对话甲.*对话乙.*对话丙.*对话丁/s)
  assert.doesNotMatch(latest, /对话戊/)
  assert.match(latest, /查看全部/)
  assert.doesNotMatch(render(history), /查看全部/)
  assert.match(render({ ...history, hasMore: true }), /查看全部/)

  const current = render(longer, '戊')
  assert.match(current, /对话甲.*对话乙.*对话丙.*对话戊/s)
  assert.doesNotMatch(current, /对话丁/)
  const selected = current.match(/<button[^>]*aria-current="true"[^>]*>/g) ?? []
  assert.equal(selected.length, 1)
  assert.match(selected[0], /title="对话戊"/)
})

test('没有历史时隐藏最近对话，侧栏和抽屉区分空列表、加载中和失败重试', () => {
  const empty = { ...history, conversations: [] }
  assert.equal(renderToStaticMarkup(<RecentConversations history={empty} {...controls} onShowAll={assert.fail} />), '')
  for (const History of [PlazaChatHistory, DirectoryHistory]) {
    const render = (state: Partial<typeof history>) => renderToStaticMarkup(<History history={{ ...empty, ...state }}
      conversationId="" {...controls} onHide={assert.fail} onShowAll={assert.fail} />)
    assert.match(render({}), /暂无历史对话/)
    assert.match(render({ loading: true }), /role="status".*加载中/s)
    const error = render({ error: '获取失败' })
    assert.match(error, /role="alert".*获取失败.*重试/s)
    assert.doesNotMatch(error, /暂无历史对话/)
  }
})
