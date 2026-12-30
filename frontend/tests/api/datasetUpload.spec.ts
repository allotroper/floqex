import assert from 'node:assert/strict'
import test from 'node:test'
import type { AxiosProgressEvent, AxiosRequestConfig } from 'axios'
import { api } from '@/api/client'
import { uploadDatasetFile } from '@/api/datasetUpload'

test('知识库上传按分片内已发送字节更新单个文件进度，未收到确认前停在 99%', async t => {
  class HashWorker {
    onmessage?: (event: { data: string }) => void
    postMessage() { queueMicrotask(() => this.onmessage?.({ data: 'b'.repeat(64) })) }
    terminate() {}
  }
  const previous = Object.getOwnPropertyDescriptor(globalThis, 'Worker')
  Object.defineProperty(globalThis, 'Worker', { configurable: true, value: HashWorker })
  t.after(() => {
    if (previous) Object.defineProperty(globalThis, 'Worker', previous)
    else Reflect.deleteProperty(globalThis, 'Worker')
  })
  const MiB = 1024 * 1024
  const file = new File([new Uint8Array(6 * MiB)], 'example.png', { type: 'image/png' })
  const progress: number[] = []
  t.mock.method(api, 'get', async () => ({ data: { status: 0, data: {
    max_file_size_mb: 20, chunk_size_mb: 5, revision: 1, system_revision: 1, inherit: true,
    can_edit: true, system_max_file_size_mb: 20, system_chunk_size_mb: 5,
  } } }))
  t.mock.method(api, 'post', async (url: string, body: FormData, config: AxiosRequestConfig) => {
    if (url.endsWith('/check-upload')) {
      assert.equal(config.onUploadProgress, undefined)
      return { data: { status: 0, data: { reused: false } } }
    }
    assert.ok(url.endsWith('/upload-chunk'))
    assert.ok(config.onUploadProgress)
    const emit = (loaded: number, total?: number) => config.onUploadProgress?.({
      loaded, total, lengthComputable: total !== undefined, bytes: loaded,
    } satisfies AxiosProgressEvent)
    if (body.get('index') === '1') {
      emit(250)
      assert.deepEqual(progress, [0])
      emit(500, 1000)
      emit(100, 1000)
      assert.deepEqual(progress, [0, 41])
      return { data: { status: 0, data: { reused: false, key: 'parts', upload_id: 'session' } } }
    }
    assert.equal(body.get('upload_id'), 'session')
    emit(500, 1000)
    emit(1000, 1000)
    assert.deepEqual(progress, [0, 41, 83, 91, 99])
    return { data: { status: 0, data: { reused: false, storage: {
      id: 'saved', name: file.name, extension: 'png', file_size: file.size,
    } } } }
  })

  const stored = await uploadDatasetFile('workspace', file, value => progress.push(value), new AbortController().signal, () => {})
  assert.equal(stored.id, 'saved')
  assert.equal(progress.at(-1), 99)
})
