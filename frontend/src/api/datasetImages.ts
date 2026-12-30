import { api, type ApiResponse } from './client'
import type { Dataset } from './workspace'

export const imageAccept = '.jpg,.jpeg,.png,.webp'
export const maxDatasetImageBytes = 5 * 1024 * 1024
export const maxImageSearchTopK = 20

export type DatasetImageStatus = 'pending' | 'indexing' | 'ready' | 'failed' | 'disabled'

export interface DatasetImage {
  id: string
  name: string
  enabled: boolean
  status: DatasetImageStatus
  error?: string
  mime_type?: string
  size_bytes?: number
}

export interface DatasetImageHit {
  image: DatasetImage
  score: number
}

export type DatasetProfile = Dataset & { model?: string; description?: string }

const path = (workspaceId: string, datasetId = '') =>
  `/v1/workspace/${encodeURIComponent(workspaceId)}/datasets${datasetId ? '/' + encodeURIComponent(datasetId) : ''}`
const item = (workspaceId: string, datasetId: string, id: string) => `${path(workspaceId, datasetId)}/images/${encodeURIComponent(id)}`
const quiet = { skipSuccessToast: true, skipErrorToast: true }

export function checkDatasetImage(file: File) {
  if (!/\.(jpe?g|png|webp)$/i.test(file.name)) return '请选择 JPEG、PNG 或 WebP 图片'
  if (!file.size || file.size > maxDatasetImageBytes) return '单张图片必须大于 0 字节且不超过 5 MiB'
  return ''
}

export const datasetImages = {
  getDataset: (workspaceId: string, datasetId: string, signal: AbortSignal) =>
    api.get<ApiResponse<{ dataset: DatasetProfile }>>(path(workspaceId, datasetId), { ...quiet, signal }),
  create: (workspaceId: string, body: {
    name: string
    description: string
    embedding_provider_id: string
    embedding_provider_model_id: string
  }, signal: AbortSignal) =>
    api.post<ApiResponse<{ dataset: DatasetProfile }>>(`${path(workspaceId)}/image-store`, body, { ...quiet, signal }),
  list: (workspaceId: string, datasetId: string, page: number, signal: AbortSignal) =>
    api.get<ApiResponse<{ images: DatasetImage[]; total: number; page_size: number }>>(`${path(workspaceId, datasetId)}/images`,
      { ...quiet, params: { page }, signal }),
  add: (workspaceId: string, datasetId: string, upload_id: string, signal: AbortSignal) =>
    api.post<ApiResponse<{ image: DatasetImage }>>(`${path(workspaceId, datasetId)}/images`, { upload_id }, { ...quiet, signal }),
  content: (workspaceId: string, datasetId: string, id: string, thumbnail: boolean, signal: AbortSignal) =>
    api.get<Blob>(`${item(workspaceId, datasetId, id)}/content`, {
      ...quiet, params: { size: thumbnail ? 'thumbnail' : undefined }, responseType: 'blob', signal,
    }),
  setEnabled: (workspaceId: string, datasetId: string, id: string, enabled: boolean, signal: AbortSignal) =>
    api.put<ApiResponse>(`${item(workspaceId, datasetId, id)}/status`, { enabled }, { ...quiet, signal }),
  retry: (workspaceId: string, datasetId: string, id: string, signal: AbortSignal) =>
    api.post<ApiResponse>(`${item(workspaceId, datasetId, id)}/retry`, undefined, { ...quiet, signal }),
  remove: (workspaceId: string, datasetId: string, id: string, signal: AbortSignal) =>
    api.delete<ApiResponse>(item(workspaceId, datasetId, id), { ...quiet, signal }),
  removeDataset: (workspaceId: string, datasetId: string, signal: AbortSignal) =>
    api.delete<ApiResponse>(path(workspaceId, datasetId), { ...quiet, signal }),
  search: (workspaceId: string, datasetId: string, input: { text: string } | { image: File },
    topK: number, threshold: number | undefined, signal: AbortSignal) => {
    const body = new FormData()
    if ('image' in input) body.append('image', input.image)
    else body.append('text', input.text)
    body.append('top_k', String(topK))
    if (threshold !== undefined) body.append('score_threshold', String(threshold))
    return api.post<ApiResponse<{ results: DatasetImageHit[] }>>(`${path(workspaceId, datasetId)}/image-hit-testing`,
      body, { ...quiet, signal, headers: { 'Content-Type': 'multipart/form-data' } })
  },
}
