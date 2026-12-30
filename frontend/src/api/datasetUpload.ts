import { isAxiosError } from 'axios'
import { api, type ApiResponse } from './client'

const MiB = 1024 * 1024
const datasetExtensions = [
  '.txt', '.md', '.markdown', '.csv', '.doc', '.docx', '.pdf', '.pptx', '.xlsx',
  '.png', '.jpg', '.jpeg', '.tif', '.tiff', '.bmp', '.webp',
]
export const datasetFileAccept = datasetExtensions.join(',')

export interface UploadLimits {
  max_file_size_mb: number
  chunk_size_mb: number
}

interface StorageSettings extends UploadLimits {
  revision: number
  system_revision: number
  inherit: boolean
  can_edit: boolean
  system_max_file_size_mb: number
  system_chunk_size_mb: number
}

const storagePath = (workspaceId: string) => `/v1/workspace/${encodeURIComponent(workspaceId)}/storage`
const validChunk = (value: number) => Number.isInteger(value) && value >= 5 && value <= 20

export async function getUploadLimits(workspaceId: string, signal: AbortSignal): Promise<UploadLimits> {
  const { data: { status, data } } = await api.get<ApiResponse<StorageSettings>>(
    `${storagePath(workspaceId)}/settings`, { signal, skipSuccessToast: true, skipErrorToast: true },
  )
  if (status !== 0 || !data || !Number.isInteger(data.max_file_size_mb) || data.max_file_size_mb < 1 ||
      !validChunk(data.chunk_size_mb) || !validChunk(data.system_chunk_size_mb) ||
      !Number.isInteger(data.revision) || !Number.isInteger(data.system_revision) ||
      !Number.isInteger(data.system_max_file_size_mb) || data.max_file_size_mb > data.system_max_file_size_mb ||
      typeof data.inherit !== 'boolean' || typeof data.can_edit !== 'boolean') {
    throw new Error('未能确认文件上传限制，请重试。')
  }
  return { max_file_size_mb: data.max_file_size_mb, chunk_size_mb: data.chunk_size_mb }
}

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
  onSettings: (settings: UploadLimits) => void,
): Promise<UploadStorage> {
  const suffix = file.name.slice(file.name.lastIndexOf('.')).toLowerCase()
  if (!datasetExtensions.includes(suffix)) throw new Error('暂不支持此格式，请按上方提示选择文件。')
  if (!file.size) throw new Error('文件为空，请重新选择。')
  // Re-read the policy at selection time so a long-open page uses the latest limits.
  const settings = await getUploadLimits(workspaceId, signal)
  signal.throwIfAborted()
  onSettings(settings)
  if (file.size > settings.max_file_size_mb * MiB) {
    throw new Error(`单个文件不能超过 ${settings.max_file_size_mb} MiB，请压缩或拆分后上传。`)
  }
  const base = storagePath(workspaceId)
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
  let reported = 0
  const reportSent = (bytes: number) => {
    if (signal.aborted) return
    const next = Math.min(99, Math.floor(bytes / file.size * 100))
    if (next > reported) {
      reported = next
      onProgress(next)
    }
  }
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

    const { data } = await api.post<ApiResponse<UploadChunkResponse>>(`${base}/upload-chunk`, form, {
      ...options,
      headers: { 'Content-Type': 'multipart/form-data' },
      onUploadProgress: ({ loaded, total }) => {
        if (typeof total === 'number' && total > 0) {
          reportSent((index - 1) * chunkSize + chunk.size * Math.min(1, loaded / total))
        }
      },
    })
    signal.throwIfAborted()
    const result = data?.data
    if (data?.status !== 0 || typeof result?.reused !== 'boolean' ||
        (index < total && (result.reused || !result.key || !result.upload_id))) {
      throw new Error('未能确认分片上传结果，请重新上传。')
    }
    previous = result
    if (index < total) reportSent(index * chunkSize)
  }
  return confirmedFile(previous, file)
}
