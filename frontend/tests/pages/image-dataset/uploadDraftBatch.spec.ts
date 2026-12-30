import assert from 'node:assert/strict'
import test from 'node:test'
import { uploadDraftBatch, type ImageUploadDraft } from '@/pages/image-dataset/uploadDraftBatch'

const draft = (id: string, status: ImageUploadDraft['status'] = 'draft'): ImageUploadDraft => ({
  id,
  file: new File([id], `${id}.png`, { type: 'image/png' }),
  status,
  progress: 0,
})

const registered = (id?: string) => ({ data: { status: 0, data: id ? { image: { id } } : {} } })

test('图库上传逐张处理，登记确认后才提交，失败不阻塞后续图片', async () => {
  const rows = [draft('already', 'submitted'), draft('one'), draft('two'), draft('three')]
  const firstFile = rows[1].file
  const events: string[] = []
  const state = new Map(rows.map(row => [row.id, row]))
  let lateProgress: (progress: number) => void = () => {}
  const dependencies = {
    upload: async (workspace: string, file: File, progress: typeof lateProgress) => {
      assert.equal(workspace, 'workspace')
      events.push(`upload:${file.name}`)
      if (file === firstFile) {
        rows[2].file = new File(['new file'], 'changed.png')
        progress(48.2)
        progress(24)
        progress(Number.NaN)
        progress(100)
        lateProgress = progress
        return { id: 'stored-one' }
      }
      if (file.name === 'two.png') throw new Error('internal backend path should never escape')
      return { id: 'stored-three' }
    },
    register: async (workspace: string, dataset: string, uploadId: string) => {
      assert.equal(workspace, 'workspace')
      assert.equal(dataset, 'gallery')
      events.push(`register:${uploadId}`)
      lateProgress(25)
      return uploadId === 'stored-one' ? registered() : registered('new-image-id')
    },
  }
  await uploadDraftBatch(rows, 'workspace', 'gallery', new AbortController().signal, (id, patch) => {
    const current = state.get(id)!
    state.set(id, { ...current, ...patch })
    events.push(`state:${id}:${patch.status ?? patch.progress}`)
  }, dependencies)
  assert.deepEqual(events, [
    'state:one:uploading', 'upload:one.png', 'state:one:48', 'state:one:99',
    'state:one:registering', 'register:stored-one', 'state:one:failed',
    'state:two:uploading', 'upload:two.png', 'state:two:failed',
    'state:three:uploading', 'upload:three.png', 'state:three:registering',
    'register:stored-three', 'state:three:submitted',
  ])
  assert.equal(state.get('one')?.uploadId, 'stored-one')
  assert.equal(state.get('one')?.progress, 100)
  assert.match(state.get('one')?.error ?? '', /登记失败/)
  assert.equal(state.get('two')?.uploadId, undefined)
  assert.equal(state.get('two')?.error, '图片上传失败，请重试。')
  assert.equal(state.get('already')?.status, 'submitted')
  assert.equal(state.get('three')?.status, 'submitted')

  const retry = state.get('one')!
  const patches: Partial<ImageUploadDraft>[] = []
  await uploadDraftBatch([retry], 'workspace', 'gallery', new AbortController().signal, (_, patch) => patches.push(patch), {
    upload: async () => { throw new Error('already uploaded files should not be uploaded again') },
    register: async (_workspace, _dataset, id) => {
      assert.equal(id, 'stored-one')
      return { data: { status: 0, data: { image: { id: 'existing-image-id', status: 'ready' } } } }
    },
  })
  assert.deepEqual(patches, [
    { status: 'registering', progress: 100, error: undefined, uploadId: 'stored-one' },
    { status: 'submitted', progress: 100, error: undefined, uploadId: 'stored-one', indexStatus: 'ready' },
  ])
})

test('图库上传取消后忽略已返回的旧请求和进度，停止剩余图片', async () => {
  for (const phase of ['upload', 'register']) {
    const controller = new AbortController()
    const statuses: ImageUploadDraft['status'][] = []
    const row = draft('one')
    if (phase === 'register') row.uploadId = 'stored'
    let registerCalls = 0
    await uploadDraftBatch([row, draft('two')], 'workspace', 'gallery', controller.signal, (_, patch) => {
      assert.equal(controller.signal.aborted, false)
      if (patch.status) statuses.push(patch.status)
    }, {
      upload: async (_workspace, _file, progress, signal) => {
        assert.equal(signal, controller.signal)
        controller.abort()
        progress(55)
        return { id: 'too-late' }
      },
      register: async (_workspace, _dataset, _id, signal) => {
        assert.equal(signal, controller.signal)
        registerCalls++
        controller.abort()
        return registered('too-late')
      },
    })
    assert.deepEqual(statuses, [phase === 'upload' ? 'uploading' : 'registering'])
    assert.equal(registerCalls, phase === 'upload' ? 0 : 1)
  }
})
