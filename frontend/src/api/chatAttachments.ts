import { api, type ApiResponse } from './client'
import { isAxiosError } from 'axios'
import { fileDigest } from '@/utils/fileDigest'

export const imageFormats = ['image/jpeg', 'image/png', 'image/webp']
export const maxAttachments = 4
export const maxImageAttachments = 4
const maxConfiguredAttachments = 20
const MiB = 1024 * 1024

export interface FileLimits {
  max_bytes: number
  max_total_bytes: number
  max_files: number
}

const imageLimits: FileLimits = { max_bytes: 5 * MiB, max_total_bytes: 12 * MiB, max_files: maxImageAttachments }
export const defaultFileLimits: FileLimits = { max_bytes: 20 * MiB, max_total_bytes: 50 * MiB, max_files: maxAttachments }

export function attachmentCountLimit(limits?: FileLimits, allowsFiles = true) {
  const max = limits?.max_files ?? maxAttachments
  return allowsFiles ? max : Math.min(max, maxImageAttachments)
}

export function imageHint(limits?: FileLimits) {
  return `仅限静态 JPEG、PNG、WebP，最多 ${attachmentCountLimit(limits, false)} 张。单张不超过 5 MiB 和 2000 万像素，合计不超过 12 MiB。`
}

function byteLimit(bytes: number) {
  return bytes % MiB === 0 ? bytes / MiB + ' MiB' : bytes.toLocaleString('zh-CN') + ' 字节'
}

export function fileHint(limits: FileLimits = defaultFileLimits) {
  return '每次最多 ' + limits.max_files + ' 个附件，单个文件最多 ' + byteLimit(limits.max_bytes) +
    '，合计最多 ' + byteLimit(limits.max_total_bytes) + '。'
}

export type ImageRef = { type: 'image'; file_id: string }
export type FileRef = { type: 'file'; file_id: string }
export type AttachmentSource = ({ type: 'image' | 'file'; file_id: string } | { type: 'image'; url: string }) & { field?: string }
export type AttachmentRef = (ImageRef | FileRef | { type: 'document'; file_id: string }) & { field?: string }
interface Metadata {
  file_id: string
  mime_type: string
  size_bytes: number
  expires_at: number
  expired: boolean
}

export interface ChatImage extends Metadata {
  type: 'image'
  width: number
  height: number
}

export interface ChatDocument extends Metadata {
  type: 'document'
  name: string
  text_bytes: number
}

export interface ChatFile extends Metadata {
  type: 'file'
  name: string
  text_bytes?: number
}

export type ChatAttachment = ChatImage | ChatDocument | ChatFile

type FileSelection = Pick<File, 'type' | 'size'> & Partial<Pick<File, 'name'>>

export function isImageFile(file: Pick<FileSelection, 'type' | 'name'>) {
  return imageFormats.includes(file.type) || /\.(?:jpe?g|png|webp)$/i.test(file.name ?? '')
}

function sizeError<T extends Pick<File, 'size'>>(files: T[], limits: FileLimits, images: boolean, counted = files) {
  if (counted.some(file => !file.size || file.size > limits.max_bytes)) {
    return (images ? '图片不能为空，单张不能超过 ' : '文件不能为空，单个不能超过 ') + byteLimit(limits.max_bytes) + '。'
  }
  if (files.reduce((sum, file) => sum + file.size, 0) > limits.max_total_bytes) {
    return (images ? '图片' : '附件') + '总大小不能超过 ' + byteLimit(limits.max_total_bytes) + '，请先压缩或移除附件。'
  }
  return ''
}

export function imageSelectionError(files: FileSelection[]) {
  if (files.some(file => !isImageFile(file) || file.type && file.type !== 'application/octet-stream' && !imageFormats.includes(file.type))) return '请选择静态 JPEG、PNG 或 WebP 图片。'
  if (files.length > maxImageAttachments) return `每次最多发送 ${maxImageAttachments} 张图片。`
  return sizeError(files, imageLimits, true)
}

export function fileSelectionError(files: FileSelection[], limits: FileLimits = defaultFileLimits) {
  if (files.length > limits.max_files) return `每次最多发送 ${limits.max_files} 个附件。`
  const images = files.filter(isImageFile)
  const imageError = imageSelectionError(images)
  return imageError || (files.length === images.length ? '' : sizeError(files, limits, false, files.filter(file => !isImageFile(file))))
}

export function validFileLimits(limits: unknown): limits is FileLimits {
  if (!limits || typeof limits !== 'object' || Array.isArray(limits)) return false
  const { max_bytes, max_total_bytes, max_files } = limits as FileLimits
  return [max_bytes, max_total_bytes, max_files].every(n => Number.isSafeInteger(n) && n > 0) &&
    max_bytes <= max_total_bytes && max_files <= maxConfiguredAttachments
}

function validID(id: string) {
  return typeof id === 'string' && /^[a-zA-Z0-9_-]{1,96}$/.test(id)
}

function validMetadata(item: Metadata) {
  return validID(item.file_id) && typeof item.mime_type === 'string' && !!item.mime_type &&
    Number.isSafeInteger(item.size_bytes) && item.size_bytes > 0 &&
    Number.isSafeInteger(item.expires_at) && typeof item.expired === 'boolean'
}

export function isChatImage(image: ChatAttachment): image is ChatImage {
  return image?.type === 'image' && validMetadata(image) && imageFormats.includes(image.mime_type) &&
    [image.width, image.height].every(n => Number.isSafeInteger(n) && n > 0)
}

export function isChatFile(item: ChatAttachment): item is ChatFile {
  return item?.type === 'file' && validMetadata(item) && item.mime_type === 'application/octet-stream' &&
    typeof item.name === 'string' && !!item.name &&
    (item.text_bytes === undefined || Number.isSafeInteger(item.text_bytes) && item.text_bytes >= 0)
}

function isChatDocument(item: ChatAttachment): item is ChatDocument {
  return item?.type === 'document' && validMetadata(item) && typeof item.name === 'string' && !!item.name &&
    Number.isSafeInteger(item.text_bytes) && item.text_bytes >= 0
}

export function attachmentName(name: string) {
  const clean = name.replace(/^.*[\\/]/, '').replace(/[\p{Cc}\p{Cf}<>:"|?*]/gu, '').trim()
  return clean && !clean.startsWith('.') ? clean : '文件'
}

// These downloads are raw attachments. Avoid executable names and Windows device names.
export function attachmentDownloadName(name: string) {
  const leaf = attachmentName(name).replace(/[ .]+$/u, '')
  const base = leaf.split('.')[0].trim()
  if (/^(?:con|prn|aux|nul|com[1-9¹²³]|lpt[1-9¹²³])$/iu.test(base)) return '文件.bin'
  if (/\.(?:app|bat|cmd|com|command|cpl|desktop|dll|exe|hta|jar|js|jse|lnk|msi|ps1|reg|scr|sh|url|vb|vbe|vbs|wsf)$/i.test(leaf)) return leaf + '.bin'
  return leaf
}

export function validAttachments(files?: ChatAttachment[], includeFiles = true) {
  return files === undefined || (Array.isArray(files) && files.length <= maxConfiguredAttachments &&
    files.every(file => isChatImage(file) || includeFiles && (isChatFile(file) || isChatDocument(file))) &&
    files.filter(file => file.type === 'image').length <= maxImageAttachments)
}

// Only send the ordered, opaque references. Never repeat metadata, browser URLs or local file names.
export function attachmentRefs(files?: AttachmentRef[]): AttachmentRef[] | undefined {
  return files?.length ? files.map(({ type, file_id, field }) => ({ type, file_id, ...(field ? { field } : {}) })) : undefined
}

export function sameAttachments(a?: AttachmentRef[], b?: AttachmentRef[]) {
  return validRefs(a) && validRefs(b) && (a?.length ?? 0) === (b?.length ?? 0) &&
    (!a || a.every((item, index) => item.type === b?.[index]?.type && item.file_id === b[index].file_id && item.field === b[index].field))
}

function validRefs(rows?: AttachmentRef[]) {
  return rows === undefined || Array.isArray(rows) && rows.every(row =>
    (row?.type === 'image' || row?.type === 'file' || row?.type === 'document') && validID(row.file_id))
}

export function attachmentTitle(files?: AttachmentRef[]) {
  if (!files?.length) return ''
  return files.some(item => item.type !== 'image') ? '文件对话（' + files.length + ' 个）' : '图片对话（' + files.length + ' 张）'
}

// Draft editors can be configured before a workspace enables uploads.
// Published apps expose the effective capability in their own catalogs.
export async function getChatAttachmentSettings(workspace: string, signal: AbortSignal) {
  const { data: { status, data } } = await api.get<ApiResponse<{ chat_images_enabled?: boolean; file_limits?: FileLimits | null }>>(
    '/v1/workspace/' + encodeURIComponent(workspace) + '/storage/settings',
    { signal, skipSuccessToast: true, skipErrorToast: true },
  )
  if (status !== 0 || !data || typeof data !== 'object' || Array.isArray(data) ||
      (data.chat_images_enabled !== undefined && typeof data.chat_images_enabled !== 'boolean') ||
      (data.file_limits != null && !validFileLimits(data.file_limits))) {
    throw new Error('无法确认工作空间的文件输入设置。')
  }
  return { enabled: data.chat_images_enabled === true, fileLimits: data.file_limits ?? undefined }
}

function uploadPath(workspace: string, app: string) {
  return '/v1/workspace/' + encodeURIComponent(workspace) + '/apps/' + encodeURIComponent(app) + '/attachments'
}

const options = { skipSuccessToast: true, skipErrorToast: true, timeout: 60000 }

export async function uploadChatAttachment(
  workspace: string, app: string, origin: 'debug' | 'plaza', file: File, signal: AbortSignal,
  digest?: string, onProgress?: (percent: number) => void,
) {
  const image = isImageFile(file)
  const path = uploadPath(workspace, app)
  const validReceipt = (item: ChatAttachment) =>
    (image ? isChatImage(item) : isChatFile(item)) && item.size_bytes === file.size && !item.expired
  const sha256 = digest ?? await fileDigest(file, signal)
  signal.throwIfAborted()
  try {
    const { data } = await api.post<ApiResponse<{ attachment: ChatAttachment | null }>>(
      path + '/check-upload', {
        origin, sha256, name: image ? '' : file.name, size_bytes: file.size,
        mime_type: image && file.type === 'application/octet-stream' ? '' : file.type,
        ...(!image && { type: 'file' }),
      }, { ...options, signal },
    )
    signal.throwIfAborted()
    const found = data?.data?.attachment
    if (data?.status !== 0 || (found !== null && (!found || !validReceipt(found)))) {
      throw new Error('无法确认文件是否已上传，请重试。')
    }
    if (found !== null) return found
  } catch (error) {
    if (!isAxiosError(error) || error.response?.status !== 404) throw error
    // An older API has no check route. An attachment authorization error
    // uses its own response, which must still stop the submission.
    const missing = error.response.data
    if (missing !== '404 page not found' && (missing?.status !== 1 || missing.message !== 'Not Found' ||
      !Array.isArray(missing.data) || missing.data.length !== 0)) throw error
  }
  signal.throwIfAborted()
  const form = new FormData()
  form.append('origin', origin)
  form.append('file', file)
  const { data } = await api.post<ApiResponse<ChatAttachment>>(path, form, {
    ...options, timeout: image ? options.timeout : 120000, signal, headers: { 'Content-Type': 'multipart/form-data' },
    onUploadProgress: onProgress && (({ loaded, total, lengthComputable }) => {
      if (!signal.aborted && lengthComputable && total !== undefined && total > 0 && Number.isFinite(total) && Number.isFinite(loaded)) {
        onProgress(Math.min(100, Math.max(0, Math.floor(loaded / total * 100))))
      }
    }),
  })
  signal.throwIfAborted()
  if (data.status !== 0 || !validReceipt(data.data)) {
    throw new Error('文件上传结果无效，请重试。')
  }
  return data.data
}

export async function readAttachment(workspace: string, app: string, item: Pick<ChatAttachment, 'type' | 'file_id' | 'mime_type' | 'size_bytes'>, signal: AbortSignal) {
  const { data } = await api.get<Blob>(uploadPath(workspace, app) + '/' + encodeURIComponent(item.file_id) + '/content',
    { ...options, signal, responseType: 'blob' })
  const expected = item.type !== 'image' ? 'application/octet-stream' : item.mime_type
  if (data.type !== expected || data.size !== item.size_bytes) throw new Error('无法读取此文件')
  return data
}
