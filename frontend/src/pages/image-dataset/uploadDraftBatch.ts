import { datasetImages, type DatasetImageStatus } from '@/api/datasetImages'
import { uploadDatasetFile } from '@/api/datasetUpload'

export interface ImageUploadDraft {
  id: string
  file: File
  status: 'draft' | 'uploading' | 'registering' | 'submitted' | 'failed'
  progress: number
  uploadId?: string
  error?: string
  edited?: boolean
  indexStatus?: DatasetImageStatus
}

interface UploadDraftBatchDependencies {
  upload: (
    workspaceId: string, file: File, onProgress: (progress: number) => void, signal: AbortSignal,
  ) => Promise<{ id: string }>
  register: (
    workspaceId: string, datasetId: string, uploadId: string, signal: AbortSignal,
  ) => Promise<{ data: { status: number; data?: { image?: { id: string; status?: DatasetImageStatus } } } }>
}

const defaultDependencies: UploadDraftBatchDependencies = {
  upload: (workspaceId, file, onProgress, signal) => uploadDatasetFile(workspaceId, file, onProgress, signal, () => {}),
  register: datasetImages.add,
}

function isConfirmedID(id: unknown): id is string {
  return typeof id === 'string' && id.trim() !== '' && id.trim() === id
}

function safeUploadError(error: unknown) {
  if (error instanceof Error && /^单个文件不能超过 [1-9][0-9]{0,5} MiB，请压缩或拆分后上传。$/.test(error.message)) {
    return error.message
  }
  return '图片上传失败，请重试。'
}

export async function uploadDraftBatch(
  rows: readonly ImageUploadDraft[],
  workspaceId: string,
  datasetId: string,
  signal: AbortSignal,
  onUpdate: (id: string, patch: Partial<ImageUploadDraft>) => void,
  dependencies: UploadDraftBatchDependencies = defaultDependencies,
): Promise<void> {
  const batch = rows.filter(row => row.status !== 'submitted').map(({ id, file, uploadId }) => ({ id, file, uploadId }))
  for (const row of batch) {
    if (signal.aborted) return
    let uploadId = isConfirmedID(row.uploadId) ? row.uploadId : undefined
    let acceptingProgress = false
    let progress = uploadId ? 100 : 0
    const update = (patch: Partial<ImageUploadDraft>) => {
      if (!signal.aborted) onUpdate(row.id, patch)
    }
    try {
      if (!uploadId) {
        update({ status: 'uploading', progress, uploadId: undefined, error: undefined })
        if (signal.aborted) return
        acceptingProgress = true
        const uploaded = await dependencies.upload(workspaceId, row.file, value => {
          if (!acceptingProgress || signal.aborted || !Number.isFinite(value)) return
          const next = Math.min(99, Math.max(0, Math.round(value)))
          if (next > progress) {
            progress = next
            update({ progress })
          }
        }, signal)
        acceptingProgress = false
        if (signal.aborted) return
        if (!isConfirmedID(uploaded?.id)) throw new Error('missing upload id')
        uploadId = uploaded.id
      }
      progress = 100
      update({ status: 'registering', progress, uploadId, error: undefined })
      if (signal.aborted) return
      const result = await dependencies.register(workspaceId, datasetId, uploadId, signal)
      if (signal.aborted) return
      if (result?.data?.status !== 0 || !isConfirmedID(result.data.data?.image?.id)) {
        throw new Error('missing registered image id')
      }
      const indexStatus = result.data.data?.image?.status
      update({ status: 'submitted', progress, uploadId, error: undefined, ...(indexStatus ? { indexStatus } : {}) })
    } catch (error) {
      acceptingProgress = false
      update({
        status: 'failed', progress, uploadId,
        error: uploadId ? '图片已上传，登记失败。重试时将直接登记。' : safeUploadError(error),
      })
    }
  }
}
