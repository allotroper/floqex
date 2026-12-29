import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import type { ReleasedApp } from '@/api/workspace'
import PlazaComposerMenu, { isFileShortcut } from '@/pages/PlazaComposerMenu'
import PlazaParameters from '@/pages/PlazaParameters'
import PlazaChatMessages from '@/pages/PlazaChatMessages'
import PlazaChatHistory, { DirectoryHistory, RecentConversations, type usePlazaHistory } from '@/pages/PlazaChatHistory'
import { plazaFileAccess, filterReleases, readDirectory, sessionActivity, workspaceReleases } from '@/pages/plazaDirectory'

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

test('纯图历史按运行区分，图片过期后保留占位，历史渲染不暴露文件标识', async () => {
  const { withTurn, mapPlazaHistoryToChat } = await import('@/pages/PlazaChat')
  const image = { type: 'image' as const, file_id: 'file_private', width: 2, height: 1, size_bytes: 7,
    mime_type: 'image/png', expired: true, expires_at: Date.now() - 10 }
  const first = mapPlazaHistoryToChat([{ role: 'user', id: '1', run_id: 'a', content: '', attachments: [image] }], 'c', true)
  const second = withTurn(first, 'b', '', '回复', true, 'history', [{ ...image, file_id: 'file_other' }])
  assert.equal(second.length, 3)
  assert.equal(second[0].attachments?.[0].file_id, 'file_private')
  assert.equal(second[1].attachments?.[0].file_id, 'file_other')
  assert.deepEqual(withTurn(second, 'b', '', '回复', true, 'history'), second)
  const html = renderToStaticMarkup(<PlazaChatMessages messages={second} workspace="w" app="a" running={false} userName="用户" appName="助手" />)
  assert.equal(html.match(/已过期/g)?.length, 2)
  assert.doesNotMatch(html, /file_private|file_other|<img/)
})

test('工作空间和当前发布版本共同控制广场文件类型，直接返回不继承主角色能力', () => {
  const app: ReleasedApp = { id: 'r1', app_id: '1', workspace_id: 'w', name: '助手', mode: 'harness',
    chat_images_enabled: true, accepts_images: true }
  const choice = { binding_id: 'b', mode: 'direct' as const, inputs: {} }
  const entry = { ...choice, inputs: [], name: '提取合同', accepts_documents: true }
  assert.equal(plazaFileAccess(app).image, '')
  assert.match(plazaFileAccess(app).file, /当前发布版本未配置接收文件/)
  assert.match(plazaFileAccess({ ...app, accepts_images: false }).all, /图片或文件/)
  assert.match(plazaFileAccess(app, undefined, undefined, [entry]).file, /请先选择/)
  assert.match(plazaFileAccess(app, choice).all, /重新选择/)
  assert.match(plazaFileAccess(app, choice, entry).image, /所选工作流/)
  assert.equal(plazaFileAccess(app, choice, entry).file, '')
  assert.match(plazaFileAccess(app, choice, { ...entry, accepts_files: false }).file, /所选工作流/)
  assert.equal(plazaFileAccess({ ...app, accepts_files: true }).file, '')
  assert.equal(plazaFileAccess(app, { ...choice, mode: 'agent' }, entry).image, '')
  assert.match(plazaFileAccess({ ...app, chat_images_enabled: false }, choice, entry).all, /工作空间未启用/)
})

test('文件和旧文档历史只显示名称及鉴权下载，到期后去掉下载按钮', () => {
  for (const type of ['file', 'document'] as const) {
    const common = { file_id: 'private_id', name: '合同.docx', size_bytes: 100,
      mime_type: 'application/octet-stream', expires_at: Date.now() + 10000 }
    const render = (expired: boolean) => renderToStaticMarkup(<PlazaChatMessages appName="助手" userName="我" running={false}
      workspace="w" app="a" messages={[{ role: 'user', id: '1', content: '', attachments: [
        type === 'file' ? { ...common, type, expired } : { ...common, type, expired, text_bytes: 33 },
      ] }]} />)
    const valid = render(false)
    assert.match(valid, /下载 合同.docx/)
    assert.doesNotMatch(valid, /private_id|<img|<iframe|href=/)
    assert.match(render(true), /文件已过期/)
    assert.doesNotMatch(render(true), /下载|private_id/)
  }
})

test('广场附件满额时仍可通过菜单选择工作流或填写对话参数', () => {
  const render = (count: number, disabled = false, unavailable = '', otherEntry?: 'workflow' | 'parameters') =>
    renderToStaticMarkup(<PlazaComposerMenu count={count} disabled={disabled} hint="可选择多个文件" formats="图片和文档"
      unavailable={unavailable} onFiles={assert.fail} onWorkflow={otherEntry === 'workflow' ? assert.fail : undefined}
      onParameters={otherEntry === 'parameters' ? assert.fail : undefined} />)
  const closed = render(0)
  assert.match(closed, /aria-label="添加文件"/)
  assert.match(closed, /aria-haspopup="menu" aria-expanded="false"/)
  assert.match(closed, /lucide-plus/)
  assert.doesNotMatch(closed, /role="menuitem"|>添加文件<|lucide-paperclip/)
  assert.doesNotMatch(render(0, false, '工作空间未启用上传'), /disabled=/)
  assert.doesNotMatch(render(3), /disabled=/)
  assert.match(render(4), /disabled=/)
  assert.doesNotMatch(render(4, false, '', 'workflow'), /disabled=/)
  assert.doesNotMatch(render(4, false, '', 'parameters'), /disabled=/)
  assert.match(render(0, true), /disabled=/)
})

test('广场对话参数按发布字段展示单文件、文件列表和不可上传字段', () => {
  const html = renderToStaticMarkup(<PlazaParameters workspace="w" app="a"
    fields={[{ name: '用途', type: 'string', value: '', required: false }]}
    fileFields={[{ name: '合同', type: 'file' }, { name: '截图', type: 'array[file]' }, { name: '未绑定', type: 'file' }]}
    attachments={{ rows: [], fileLimits: { max_files: 9, max_bytes: 1048576, max_total_bytes: 12582912 }, replaceRows: () => assert.fail() }}
    acceptsFiles
    unavailable={(type, field) => field === '未绑定' ? '请检查文件读取节点' : field === '截图' && type === 'file' ? '只接收图片' : ''}
    onDismiss={assert.fail} onConfirm={() => assert.fail()} />)
  assert.match(html, /会话参数.*用途.*本条消息附件/s)
  assert.match(html, /<input type="file" hidden="" aria-label="选择 合同 的附件"\/>/)
  assert.match(html, /<input type="file" hidden="" aria-label="选择 截图 的附件" multiple="" accept="image\//)
  assert.match(html, /aria-label="未绑定".*请检查文件读取节点/s)
  assert.match(html, /<footer>.*本条消息附件 0 \/ 9/s)
  assert.doesNotMatch(html, /选择 未绑定 的附件|可拖拽或粘贴，最多/)
})

test('文件快捷键只响应系统对应的组合键，输入法和普通输入保持原样', () => {
  const apple = typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
  const press = (options: Record<string, unknown>) => isFileShortcut({
    key: 'u', ctrlKey: !apple, metaKey: apple, shiftKey: false, altKey: false, nativeEvent: { isComposing: false }, ...options,
  } as Parameters<typeof isFileShortcut>[0])
  assert.equal(press({}), true)
  assert.equal(press({ ctrlKey: false, metaKey: false }), false)
  assert.equal(press({ ctrlKey: apple, metaKey: !apple }), false)
  assert.equal(press({ key: 'Enter' }), false)
  assert.equal(press({ shiftKey: true }), false)
  assert.equal(press({ nativeEvent: { isComposing: true } }), false)
})
