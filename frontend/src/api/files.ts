import { api, type ApiResponse } from './client'
import type { UploadStorage } from './datasetUpload'

export interface WorkspaceFile extends UploadStorage {
  workspace_id: string
  workspace_name: string
  user_id: string
  user_name: string
  created_at: string | null
  archived: boolean
}

export interface FilePage {
  items: WorkspaceFile[]
  total: number
  total_bytes: number
  can_manage_all: boolean
}

export interface FileSettings {
  revision: number
  system_revision: number
  inherit: boolean
  can_edit: boolean
  max_file_size_mb: number
  chunk_size_mb: number
  system_max_file_size_mb: number
  system_chunk_size_mb: number
}

const silent = { skipSuccessToast: true, skipErrorToast: true }
const base = (workspaceId: string) => `/v1/workspace/${encodeURIComponent(workspaceId)}/storage`

export const minChunkMiB = 5
export const maxChunkMiB = 20
const validChunk = (value: number) => Number.isInteger(value) && value >= minChunkMiB && value <= maxChunkMiB

function settingsResult({ status, data }: ApiResponse<FileSettings>) {
  if (status !== 0 || !data || !Number.isInteger(data.max_file_size_mb) || data.max_file_size_mb < 1 ||
      !validChunk(data.chunk_size_mb) || !validChunk(data.system_chunk_size_mb) ||
      !Number.isInteger(data.revision) || !Number.isInteger(data.system_revision) ||
      !Number.isInteger(data.system_max_file_size_mb) || data.max_file_size_mb > data.system_max_file_size_mb ||
      typeof data.inherit !== 'boolean' || typeof data.can_edit !== 'boolean') {
    throw new Error('未能确认文件上传设置，请重试。')
  }
  return data
}

export async function getFileSettings(workspaceId: string, signal: AbortSignal) {
  const { data } = await api.get<ApiResponse<FileSettings>>(`${base(workspaceId)}/settings`, { ...silent, signal })
  return settingsResult(data)
}

export async function saveFileSettings(
  workspaceId: string,
  input: Pick<FileSettings, 'revision' | 'system_revision' | 'inherit' | 'max_file_size_mb' | 'chunk_size_mb'>,
  signal: AbortSignal,
) {
  const { data } = await api.put<ApiResponse<FileSettings>>(`${base(workspaceId)}/settings`, input, { ...silent, signal })
  return settingsResult(data)
}

export async function listFiles(
  workspaceId: string,
  params: { keyword: string; extension: string; archived: boolean; page: number; per_page: number },
  signal: AbortSignal,
) {
  const { data } = await api.get<ApiResponse<FilePage>>(`${base(workspaceId)}/files`, { ...silent, params, signal })
  if (data.status !== 0 || !Array.isArray(data.data?.items) ||
      !Number.isInteger(data.data.total) || !Number.isFinite(data.data.total_bytes) ||
      typeof data.data.can_manage_all !== 'boolean' ||
      data.data.items.some(file => file.workspace_id !== workspaceId || file.archived !== params.archived)) {
    throw new Error('未能确认文件列表，请重试。')
  }
  return data.data
}

export async function updateFile(
  workspaceId: string,
  fileId: string,
  input: { name: string } | { archived: boolean },
  signal: AbortSignal,
) {
  const action = 'name' in input ? 'name' : 'archive'
  const path = `${base(workspaceId)}/files/${encodeURIComponent(fileId)}/${action}`
  const { data } = await api.put<ApiResponse>(path, input, { ...silent, signal })
  if (data.status !== 0) throw new Error('未能确认文件更新结果，请刷新后重试。')
}

export async function downloadFile(workspaceId: string, file: WorkspaceFile, signal: AbortSignal) {
  const path = `${base(workspaceId)}/files/${encodeURIComponent(file.id)}/download`
  const { data, headers } = await api.get<Blob>(path, { ...silent, signal, responseType: 'blob' })
  if (signal.aborted) return
  if (!/^attachment\b/i.test(headers['content-disposition'] ?? '') || data.size !== file.file_size) {
    throw new Error('下载的文件不完整，请重试。')
  }
  const url = URL.createObjectURL(data)
  const link = document.createElement('a')
  link.href = url
  link.download = file.name
  link.click()
  window.setTimeout(() => URL.revokeObjectURL(url), 1000)
}
