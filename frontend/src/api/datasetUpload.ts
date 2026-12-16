import { api, type ApiResponse } from './client'

const CHUNK_SIZE = 5 * 1024 * 1024
const MAX_FILE_SIZE = 20 * 1024 * 1024
const extensions = [
  '.txt', '.md', '.markdown', '.csv', '.doc', '.docx', '.pdf', '.pptx', '.xlsx',
  '.png', '.jpg', '.jpeg', '.tif', '.tiff', '.bmp', '.webp',
]
export const datasetFileAccept = extensions.join(',')

export interface UploadStorage {
  id: string
  name: string
  file_size: number
  extension: string
}

interface UploadChunkResponse {
  key: string
  upload_id: string
  storage?: UploadStorage
}

export async function uploadDatasetFile(
  workspaceId: string,
  file: File,
  onProgress: (progress: number) => void,
  signal: AbortSignal,
): Promise<UploadStorage> {
  const suffix = file.name.slice(file.name.lastIndexOf('.')).toLowerCase()
  if (!extensions.includes(suffix)) throw new Error('暂不支持此格式，请按上方提示选择文件。')
  if (!file.size) throw new Error('文件为空，请重新选择。')
  if (file.size > MAX_FILE_SIZE) throw new Error('单个文件不能超过 20 MB，请压缩或拆分后上传。')

  const total = Math.ceil(file.size / CHUNK_SIZE)
  let previous: UploadChunkResponse | undefined
  for (let index = 1; index <= total; index++) {
    const chunk = file.slice((index - 1) * CHUNK_SIZE, index * CHUNK_SIZE)
    const form = new FormData()
    form.append('chunk', chunk, file.name)
    form.append('index', String(index))
    form.append('total', String(total))
    form.append('type', 'datasets')
    form.append('name', file.name)
    if (previous) {
      form.append('key', previous.key)
      form.append('upload_id', previous.upload_id)
    }

    const { data } = await api.post<ApiResponse<UploadChunkResponse>>(
      `/v1/workspace/${workspaceId}/storage/upload-chunk`,
      form,
      {
        signal,
        headers: { 'Content-Type': 'multipart/form-data' },
        skipSuccessToast: true,
        skipErrorToast: true,
      },
    )
    const result = data?.data
    if (data?.status !== 0 || !result || (index < total && (!result.key || !result.upload_id))) {
      throw new Error('未能确认分片上传结果，请重新上传。')
    }
    previous = result
    if (index < total) onProgress(Math.round((index / total) * 100))
  }
  const storage = previous?.storage
  if (!storage?.id || !storage.name || !storage.extension || storage.file_size !== file.size) {
    throw new Error('未能确认文件完整上传，请重新上传。')
  }
  return storage
}
