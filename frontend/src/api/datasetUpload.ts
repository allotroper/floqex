import { isAxiosError } from 'axios'
import { api, type ApiResponse } from './client'
import { getFileSettings, type FileSettings } from './files'

const MiB = 1024 * 1024
export const datasetExtensions = [
  '.txt', '.md', '.markdown', '.csv', '.doc', '.docx', '.pdf', '.pptx', '.xlsx',
  '.png', '.jpg', '.jpeg', '.tif', '.tiff', '.bmp', '.webp',
]
export const datasetFileAccept = datasetExtensions.join(',')

export interface UploadStorage {
  id: string
  name: string
  file_size: number
  extension: string
  reused?: boolean
}

interface UploadCheck {
  reused: boolean
  storage?: UploadStorage
}

interface UploadChunkResponse extends UploadCheck {
  key?: string
  upload_id?: string
}

async function hashFile(file: File, signal: AbortSignal): Promise<string> {
  signal.throwIfAborted()
  const worker = new Worker(new URL('../utils/fileHash.worker.ts', import.meta.url), { type: 'module' })
  let cancel: (() => void) | undefined
  try {
    return await new Promise<string>((resolve, reject) => {
      cancel = () => reject(signal.reason)
      signal.addEventListener('abort', cancel, { once: true })
      const fail = () => reject(new Error('无法校验文件内容，请重新选择文件。'))
      worker.onerror = worker.onmessageerror = fail
      worker.onmessage = ({ data }) => {
        if (typeof data === 'string' && /^[a-f0-9]{64}$/.test(data)) resolve(data)
        else fail()
      }
      worker.postMessage(file)
    })
  } finally {
    if (cancel) signal.removeEventListener('abort', cancel)
    worker.terminate()
  }
}

function confirmedFile(result: UploadCheck | undefined, file: File): UploadStorage {
  const storage = result?.storage
  if (typeof storage?.id !== 'string' || !storage.id || typeof storage.name !== 'string' || !storage.name ||
      typeof storage.extension !== 'string' || !storage.extension || storage.file_size !== file.size) {
    throw new Error('未能确认文件完整上传，请重新上传。')
  }
  return { ...storage, reused: result?.reused === true }
}

export async function uploadDatasetFile(
  workspaceId: string,
  file: File,
  onProgress: (progress: number) => void,
  signal: AbortSignal,
  onSettings: (settings: FileSettings) => void,
): Promise<UploadStorage> {
  const suffix = file.name.slice(file.name.lastIndexOf('.')).toLowerCase()
  if (!datasetExtensions.includes(suffix)) throw new Error('暂不支持此格式，请按上方提示选择文件。')
  if (!file.size) throw new Error('文件为空，请重新选择。')
  // Re-read the policy at selection time so a long-open page uses the latest limits.
  const settings = await getFileSettings(workspaceId, signal)
  signal.throwIfAborted()
  onSettings(settings)
  if (file.size > settings.max_file_size_mb * MiB) {
    throw new Error(`单个文件不能超过 ${settings.max_file_size_mb} MiB，请压缩或拆分后上传。`)
  }
  const base = `/v1/workspace/${encodeURIComponent(workspaceId)}/storage`
  const options = { signal, skipSuccessToast: true, skipErrorToast: true }
  const sha256 = await hashFile(file, signal)
  signal.throwIfAborted()
  // Legacy originals are fingerprinted in bounded batches. A partial check
  // must never fall through to an upload or require hashing the local file again.
  for (let attempt = 0; ; attempt++) {
    try {
      const { data: check } = await api.post<ApiResponse<UploadCheck>>(
        `${base}/check-upload`, { sha256, name: file.name, file_size: file.size }, options,
      )
      signal.throwIfAborted()
      if (check?.status !== 0 || typeof check.data?.reused !== 'boolean' || (!check.data.reused && check.data.storage)) {
        throw new Error('暂时无法确认文件是否重复，请重试。')
      }
      if (check.data.reused) return confirmedFile(check.data, file)
      break
    } catch (err) {
      signal.throwIfAborted()
      if (attempt >= 7 || !isAxiosError(err) || err.response?.status !== 409 ||
          err.response.data?.code !== 'UPLOAD_CHECK_PENDING') throw err
    }
  }

  onProgress(0)
  const chunkSize = settings.chunk_size_mb * MiB
  const total = Math.ceil(file.size / chunkSize)
  let previous: UploadChunkResponse | undefined
  for (let index = 1; index <= total; index++) {
    const chunk = file.slice((index - 1) * chunkSize, index * chunkSize)
    const form = new FormData()
    form.append('chunk', chunk, file.name)
    form.append('index', String(index))
    form.append('total', String(total))
    form.append('type', 'datasets')
    form.append('name', file.name)
    form.append('sha256', sha256)
    if (previous?.key && previous.upload_id) {
      form.append('key', previous.key)
      form.append('upload_id', previous.upload_id)
    }

    const { data } = await api.post<ApiResponse<UploadChunkResponse>>(
      `${base}/upload-chunk`, form, { ...options, headers: { 'Content-Type': 'multipart/form-data' } },
    )
    signal.throwIfAborted()
    const result = data?.data
    if (data?.status !== 0 || typeof result?.reused !== 'boolean' ||
        (index < total && (result.reused || !result.key || !result.upload_id))) {
      throw new Error('未能确认分片上传结果，请重新上传。')
    }
    previous = result
    if (index < total) onProgress(Math.min(99, Math.round((index * chunkSize / file.size) * 100)))
  }
  return confirmedFile(previous, file)
}
