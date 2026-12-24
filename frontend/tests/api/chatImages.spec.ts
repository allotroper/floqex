import assert from 'node:assert/strict'
import test from 'node:test'
import { createHash } from 'node:crypto'
import { AxiosError } from 'axios'
import { api } from '@/api/client'
import { createAttachmentDraft } from '@/components/attachmentDraft'
import { harnessApi } from '@/api/harness'
import { workflowApi } from '@/api/workflow'
import { workspaceApi } from '@/api/workspace'
import {
  getChatImagesEnabled, imageSelectionError, attachmentRefs, sameAttachments, validAttachments,
  uploadChatAttachment, readAttachment, requireImageRefs, documentFile, documentName, fileSelectionError,
  documentTextError, attachmentTitle, type ChatImage, type ChatDocument,
} from '@/api/chatAttachments'

const uploadMiss = { data: { status: 0, data: { attachment: null } } }
const checkUpload = (url: string) => url.endsWith('/check-upload')

const image: ChatImage = {
  type: 'image', file_id: 'file_01', expired: false, expires_at: Date.now() + 100000,
  width: 10, height: 6, mime_type: 'image/png', size_bytes: 5,
}

test('调试仅在当前工作空间明确开放时启用图片上传，旧版配置保持文字输入', async t => {
  const signal = new AbortController().signal
  let result: unknown = { status: 0, data: { chat_images_enabled: true, can_edit: false } }
  const get = t.mock.method(api, 'get', async () => ({ data: result }))
  assert.equal(await getChatImagesEnabled('work/a', signal), true)
  const [path, config] = get.mock.calls[0].arguments
  assert.equal(path, '/v1/workspace/work%2Fa/storage/settings')
  assert.equal(config?.signal, signal)
  assert.equal(config?.skipErrorToast, true)
  for (const data of [{ chat_images_enabled: false }, { can_edit: true }]) {
    result = { status: 0, data }
    assert.equal(await getChatImagesEnabled('b', signal), false)
  }
  for (const invalid of [{ status: 0, data: { chat_images_enabled: 'true' } },
    { status: 1, data: { chat_images_enabled: true } }, { status: 0, data: null }]) {
    result = invalid
    await assert.rejects(() => getChatImagesEnabled('b', signal), /文件输入设置/)
  }
})

test('本轮图片保留选择顺序，只把标识和类型提交给运行入口', () => {
  const second = { ...image, file_id: 'file_02' }
  const images = [second, image]
  assert.deepEqual(attachmentRefs(images), [{ type: 'image', file_id: second.file_id }, { type: 'image', file_id: image.file_id }])
  assert.ok(sameAttachments(images, attachmentRefs(images)))
  assert.ok(!sameAttachments(images, images.slice().reverse()))
  assert.ok(!sameAttachments(images, [image]))
  assert.ok(sameAttachments([], undefined))
  assert.equal(attachmentRefs([]), undefined)
  assert.ok(validAttachments(images))
  assert.ok(!validAttachments([{ ...image, file_id: '../test' }]))
  assert.ok(!validAttachments([{ ...image, mime_type: 'image/svg+xml' }]))
  assert.ok(!validAttachments(null as unknown as ChatImage[]))
})

test('选图时检查类型、单张大小、张数和总大小', () => {
  const png = { type: 'image/png', size: 5 * 1024 * 1024 }
  const jpg = { type: 'image/jpeg', size: 2 * 1024 * 1024 }
  assert.equal(imageSelectionError([png, png, jpg]), '')
  assert.match(imageSelectionError([{ ...png, size: 0 }]), /不能为空/)
  assert.match(imageSelectionError([{ ...png, size: png.size + 1 }]), /5 MiB/)
  assert.match(imageSelectionError([png, png, { ...jpg, size: jpg.size + 1 }]), /12 MiB/)
  assert.match(imageSelectionError(Array(5).fill(jpg)), /4 张/)
  assert.match(imageSelectionError([{ ...png, type: 'image/gif' }]), /静态/)
})

test('站内上传携带入口身份，预览通过同一应用的受保护接口读取', async t => {
  const file = new File(['image'], 'image.png', { type: image.mime_type })
  const signal = new AbortController().signal
  const path = '/v1/workspace/w/apps/a/attachments'
  const post = t.mock.method(api, 'post', async (url: string) =>
    checkUpload(url) ? uploadMiss : { data: { status: 0, data: image } })
  const get = t.mock.method(api, 'get', async () => ({ data: file }))
  for (const origin of ['debug', 'plaza'] as const) {
    const uploaded = await uploadChatAttachment('w', 'a', origin, file, signal)
    const [checkPath, payload, checkOptions] = post.mock.calls.at(-2)!.arguments
    assert.equal(checkPath, path + '/check-upload')
    assert.deepEqual(payload, {
      origin, sha256: createHash('sha256').update('image').digest('hex'),
      name: '', size_bytes: file.size, mime_type: file.type,
    })
    assert.equal(checkOptions?.signal, signal)
    const [url, form, options] = post.mock.calls.at(-1)!.arguments
    assert.equal(url, path)
    assert.ok(form instanceof FormData)
    assert.equal(form.get('origin'), origin)
    assert.equal(form.get('file'), file)
    assert.equal(options?.signal, signal)
    assert.equal(await readAttachment('w', 'a', uploaded, signal), file)
    assert.equal(get.mock.calls.at(-1)!.arguments[0], path + '/file_01/content')
    assert.equal(get.mock.calls.at(-1)!.arguments[1]?.responseType, 'blob')
  }
})

test('工作流与 Agent 的调试、发布运行都在顶层传图片，不占用 inputs.files', async t => {
  const attachments = requireImageRefs(attachmentRefs([image]))
  const post = t.mock.method(api, 'post', async () => ({ data: {} }))
  const agent = harnessApi('w', 'a')
  await agent.debug('', 'r', 1, undefined, undefined, attachments)
  await agent.submit('', 'p', 'c', undefined, undefined, undefined, attachments)
  for (const call of post.mock.calls) {
    const body = call.arguments[1] as Record<string, unknown>
    assert.equal(body.query, '')
    assert.deepEqual(body.attachments, attachments)
    assert.ok(!('inputs' in body))
  }
  const original = Object.getOwnPropertyDescriptor(globalThis, 'localStorage')
  Object.defineProperty(globalThis, 'localStorage', { configurable: true, value: { getItem: () => null } })
  t.after(() => {
    if (original) Object.defineProperty(globalThis, 'localStorage', original)
    else Reflect.deleteProperty(globalThis, 'localStorage')
  })
  const sent: unknown[] = []
  t.mock.method(globalThis, 'fetch', async (_url: string, init: RequestInit) => {
    sent.push(JSON.parse(String(init.body)))
    return Response.json({})
  })
  const inputs = { files: '普通参数' }
  await workflowApi.runWorkflow('w', 'a', inputs, attachments)
  await workspaceApi.runReleasedApp('w', 'a', { query: '', inputs, attachments })
  await workflowApi.runWorkflow('w', 'a', inputs)
  assert.deepEqual(sent, [{ inputs, attachments }, { query: '', inputs, attachments }, { inputs }])
})

const document: ChatDocument = {
  type: 'document', file_id: 'doc_01', name: '说明.PDF', mime_type: 'application/pdf',
  size_bytes: 5, text_bytes: 32768, expired: false, expires_at: Date.now() + 100000,
}

test('图片和文档共享个数及大小限制，文档按扩展名识别和累加提取字节数', () => {
  for (const ext of ['txt', 'MD', 'markdown', 'csv', 'PDF', 'xlsx', 'docx', 'pptx']) {
    const file = { name: '文件.' + ext, size: 1, type: '' }
    assert.ok(documentFile(file))
    assert.equal(fileSelectionError([file]), '')
    assert.ok(imageSelectionError([file]))
  }
  const file = { name: 'a.md', size: 4 * 1024 * 1024, type: '' }
  const png = { name: 'a.png', size: 4 * 1024 * 1024, type: 'image/png' }
  assert.equal(fileSelectionError([png, file, file]), '')
  assert.match(fileSelectionError([png, file, file, file]), /12 MiB/)
  assert.match(fileSelectionError([png, file, file, png, file]), /4 个/)
  assert.match(fileSelectionError([{ ...file, name: 'a.md.zip' }]), /支持/)
  assert.equal(documentTextError([document, image, document]), '')
  assert.match(documentTextError([document, { ...document, text_bytes: 32769 }]), /64 KiB/)
  assert.equal(documentName('../测试.docx'), '测试.docx')
  assert.equal(documentName('报告.pdf.exe'), '文档')
})

test('广场图文混排只传有序类型和标识，拒绝调试提交文档或回执冒用类型', async t => {
  const attachments = attachmentRefs([document, image])
  assert.deepEqual(attachments, [{ type: 'document', file_id: document.file_id }, { type: 'image', file_id: image.file_id }])
  assert.ok(validAttachments([document, image]))
  assert.ok(!validAttachments([document], false))
  assert.ok(!sameAttachments([document], [{ type: 'image', file_id: document.file_id }]))
  assert.ok(!sameAttachments([document, image], [image, document]))
  assert.throws(() => requireImageRefs(attachments), /只接收图片/)
  assert.equal(attachmentTitle(attachments), '文件对话（2 个）')
  const post = t.mock.method(api, 'post', async (url: string) =>
    checkUpload(url) ? uploadMiss : { data: { status: 0, data: document } })
  const signal = new AbortController().signal
  const file = new File(['hello'], 'a.pdf', { type: 'application/octet-stream' })
  await assert.rejects(() => uploadChatAttachment('w', 'a', 'debug', file, signal), /广场/)
  assert.equal(post.mock.calls.length, 0)
  assert.deepEqual(await uploadChatAttachment('w', 'a', 'plaza', file, signal), document)
  assert.equal((post.mock.calls[0].arguments[1] as { name: string }).name, file.name)
  assert.ok((post.mock.calls[1].arguments[2]?.timeout ?? 0) > 60000)
  await assert.rejects(() => uploadChatAttachment('w', 'a', 'plaza',
    new File(['hello'], 'a.png', { type: 'image/png' }), signal), /上传结果无效/)
  await harnessApi('w', 'a').submit('', 'p', 'c', undefined, undefined, undefined, attachments)
  assert.deepEqual((post.mock.calls.at(-1)!.arguments[1] as { attachments: unknown }).attachments, attachments)
  const get = t.mock.method(api, 'get', async () => ({ data: file }))
  assert.equal(await readAttachment('w', 'a', document, signal), file)
  assert.equal(get.mock.calls[0].arguments[0], '/v1/workspace/w/apps/a/attachments/doc_01/content')
  await assert.rejects(() => readAttachment('w', 'a', { ...document, size_bytes: 10 }, signal), /无法读取/)
})

const png = new File(['image'], 'image.png', { type: image.mime_type })
const pdf = new File(['hello'], 'a.pdf', { type: document.mime_type })

test('广场草稿只在发送时上传，保留排序，移除和切换应用时释放本地预览', async t => {
  const draft = createAttachmentDraft('w', 'a', 'plaza', true)
  t.after(draft.reset)
  const revoked = t.mock.method(URL, 'revokeObjectURL')
  let finish!: () => void
  const pause = new Promise<void>(resolve => { finish = resolve })
  const post = t.mock.method(api, 'post', async (url: string, form: FormData) => {
    if (checkUpload(url)) return uploadMiss
    const doc = form.get('file') === pdf
    if (doc) await pause
    return { data: { status: 0, data: doc ? document : image } }
  })
  const different = new File(['other'], 'other.png', { type: png.type })
  await draft.append([png, pdf, different])
  const [first, , removed] = draft.snapshot().rows
  assert.match(first.url, /^blob:/)
  draft.remove(removed)
  draft.move(1, 0)
  draft.setVisible(false)
  assert.deepEqual(revoked.mock.calls.map(c => c.arguments[0]), [removed.url, first.url])
  assert.equal(await draft.prepare(), undefined)
  draft.setVisible(true)
  assert.notEqual(draft.snapshot().rows[1].url, first.url)
  assert.equal(post.mock.calls.length, 0)

  const sending = draft.prepare()
  assert.ok(draft.snapshot().uploading)
  assert.equal(await draft.prepare(), undefined)
  await draft.append([png])
  draft.move(0, 1)
  draft.remove(draft.snapshot().rows[1])
  assert.deepEqual(draft.snapshot().rows.map(row => row.file), [pdf, png])
  finish()
  assert.deepEqual(await sending, { receipts: [document, image], refs: attachmentRefs([document, image]) })
  assert.equal(draft.snapshot().uploading, false)
  draft.reset()
  assert.equal(revoked.mock.calls.length, 3)
  assert.deepEqual(await draft.prepare(), { receipts: [], refs: undefined })
  assert.equal(post.mock.calls.length, 4)
})

test('部分上传失败不返回可发送的附件，重新发送只补传失败项，未确认会话可要求全部重传', async t => {
  const draft = createAttachmentDraft('w', 'a', 'plaza', true)
  t.after(draft.reset)
  const sent: FormDataEntryValue[] = []
  t.mock.method(api, 'post', async (url: string, form: FormData) => {
    if (checkUpload(url)) return uploadMiss
    const file = form.get('file')!
    sent.push(file)
    if (file === png && sent.length <= 2) throw { response: { status: 507, data: { message: '存储空间不足' } } }
    return { data: { status: 0, data: file === png ? image : document } }
  })
  await draft.append([png, pdf])
  assert.equal(await draft.prepare(), undefined)
  assert.equal(draft.snapshot().rows[0].error, '存储空间不足')
  assert.equal(draft.snapshot().rows[1].receipt, document)
  assert.equal(draft.snapshot().uploading, false)
  draft.move(1, 0)
  assert.deepEqual((await draft.prepare())?.refs, attachmentRefs([document, image]))
  assert.deepEqual(sent, [png, pdf, png])
  draft.requireReupload()
  assert.equal(sent.length, 3)
  assert.deepEqual((await draft.prepare())?.refs, attachmentRefs([document, image]))
  assert.deepEqual(sent, [png, pdf, png, pdf, png])
})

test('取消、切换和清空草稿都会中断上传，迟到的响应不会触发提交或覆盖下一批', async t => {
  const draft = createAttachmentDraft('w', 'a', 'debug', true)
  t.after(draft.reset)
  let finish!: () => void
  const pause = new Promise<void>(resolve => { finish = resolve })
  let count = 0
  const post = t.mock.method(api, 'post', async () => {
    const old = ++count < 4
    if (old) await pause
    return { data: { status: 0, data: { attachment: old ? { ...image, file_id: 'stale' } : image } } }
  })
  await draft.append([png])
  const cancelled = draft.prepare()
  draft.cancel()
  const hidden = draft.prepare()
  draft.setVisible(false)
  draft.setVisible(true)
  const cleared = draft.prepare()
  draft.reset()
  for (const call of post.mock.calls) assert.ok(call.arguments[2]?.signal?.aborted)
  await draft.append([png])
  assert.deepEqual((await draft.prepare())?.refs, attachmentRefs([image]))
  finish()
  assert.deepEqual(await Promise.all([cancelled, hidden, cleared]), [undefined, undefined, undefined])
  assert.equal(draft.snapshot().rows[0].receipt, image)
})

test('选取校验、解析总量与过期回执均阻止错误提交，关闭附件能力时仍允许纯文字', async t => {
  const post = t.mock.method(api, 'post', async (url: string) => checkUpload(url) ? uploadMiss : ({
    data: { status: 0, data: { ...document, text_bytes: 33000 } },
  }))
  const disabled = createAttachmentDraft('w', 'a', 'debug', false)
  await disabled.append([png])
  assert.deepEqual(await disabled.prepare(), { receipts: [], refs: undefined })
  const debug = createAttachmentDraft('w', 'a', 'debug', true)
  await debug.append([pdf])
  assert.ok(debug.snapshot().error)
  assert.equal(await debug.prepare(), undefined)
  assert.equal(post.mock.calls.length, 0)

  const draft = createAttachmentDraft('w', 'a', 'plaza', true)
  await draft.append([pdf, new File(['other'], 'b.pdf', { type: pdf.type })])
  assert.equal(await draft.prepare(), undefined)
  assert.equal(post.mock.calls.length, 4)
  draft.remove(draft.snapshot().rows[1])
  assert.deepEqual((await draft.prepare())?.refs, attachmentRefs([document]))
  assert.equal(post.mock.calls.length, 4)
  t.mock.method(Date, 'now', () => document.expires_at + 1)
  assert.equal(await draft.prepare(), undefined)
  assert.match(draft.snapshot().error, /过期/)
  assert.equal(post.mock.calls.length, 6)
})


test('内容相同的文件即使改名也只在草稿中保留一份，选文件时没有网络请求', async t => {
  const draft = createAttachmentDraft('w', 'a', 'plaza', true)
  t.after(draft.reset)
  const post = t.mock.method(api, 'post', async () => {
    throw new Error('unexpected request')
  })
  const renamed = new File(['image'], 'renamed.png', { type: png.type })
  await draft.append([png, renamed, pdf])
  await draft.append([renamed])
  assert.deepEqual(draft.snapshot().rows.map(row => row.file), [png, pdf])
  assert.match(draft.snapshot().notice, /内容相同/)
  assert.equal(draft.snapshot().error, '')
  assert.equal(post.mock.calls.length, 0)
})

test('切换应用会中止正在检查的本地文件，旧结果不会追加到下一批', async t => {
  const draft = createAttachmentDraft('w', 'a', 'debug', true)
  t.after(draft.reset)
  let finish!: () => void
  const pending = new Promise<void>(resolve => { finish = resolve })
  const file = new File(['image'], 'old.png', { type: png.type })
  const bytes = file.slice()
  t.mock.method(bytes, 'arrayBuffer', async () => {
    await pending
    return new TextEncoder().encode('image').buffer
  })
  t.mock.method(file, 'slice', () => bytes)
  const old = draft.append([file])
  assert.equal(draft.snapshot().checking, true)
  assert.equal(await draft.prepare(), undefined)
  draft.setVisible(false)
  draft.setVisible(true)
  await draft.append([png])
  finish()
  await old
  assert.deepEqual(draft.snapshot().rows.map(row => row.file), [png])
  assert.equal(draft.snapshot().checking, false)
})

test('连续选择会依次检查两批文件，全部检查完之前不能发送', async t => {
  const draft = createAttachmentDraft('w', 'a', 'plaza', true)
  t.after(draft.reset)
  let finish!: () => void
  const pending = new Promise<void>(resolve => { finish = resolve })
  const file = new File(['image'], 'first.png', { type: png.type })
  const bytes = file.slice()
  t.mock.method(bytes, 'arrayBuffer', async () => {
    await pending
    return new TextEncoder().encode('image').buffer
  })
  t.mock.method(file, 'slice', () => bytes)
  const first = draft.append([file])
  const second = draft.append([png, pdf])
  assert.equal(draft.snapshot().checking, true)
  assert.equal(await draft.prepare(), undefined)
  finish()
  await Promise.all([first, second])
  assert.deepEqual(draft.snapshot().rows.map(row => row.file), [file, pdf])
  assert.match(draft.snapshot().notice, /内容相同/)
  assert.equal(draft.snapshot().checking, false)
})

test('哈希命中时只使用新回执，旧版接口缺失时兼容原上传，权限错误不会回退', async t => {
  const signal = new AbortController().signal
  const found = { ...image, file_id: 'fresh' }
  let mode: 'hit' | 'old' | 'denied' = 'hit'
  const post = t.mock.method(api, 'post', async (url: string) => {
    if (!checkUpload(url)) return { data: { status: 0, data: image } }
    if (mode === 'hit') return { data: { status: 0, data: { attachment: found } } }
    const error = new AxiosError('not found')
    Object.assign(error, { response: { status: 404, data: mode === 'old'
      ? { status: 1, message: 'Not Found', data: [] } : { status: 1, message: '附件不存在或无权访问' } } })
    throw error
  })
  assert.deepEqual(await uploadChatAttachment('w', 'a', 'plaza', png, signal), found)
  assert.equal(post.mock.calls.length, 1)
  mode = 'old'
  assert.deepEqual(await uploadChatAttachment('w', 'a', 'plaza', png, signal), image)
  assert.equal(post.mock.calls.length, 3)
  mode = 'denied'
  await assert.rejects(() => uploadChatAttachment('w', 'a', 'plaza', png, signal), /not found/)
  assert.equal(post.mock.calls.length, 4)
})
