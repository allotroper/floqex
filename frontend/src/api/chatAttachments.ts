import { api, type ApiResponse } from './client'
import { isAxiosError } from 'axios'
import { fileDigest } from '@/utils/fileDigest'

export const imageFormats = ['image/jpeg', 'image/png', 'image/webp']
export const documentExtensions = ['.txt', '.md', '.markdown', '.csv', '.docx', '.pdf', '.xlsx', '.pptx']
export const maxAttachments = 4
const MiB = 1024 * 1024
export const imageHint = '仅限静态 JPEG、PNG、WebP，最多 4 张。单张不超过 5 MiB 和 2000 万像素，合计不超过 12 MiB。'
const documentFormats = 'TXT、Markdown、CSV、Word（DOCX）、PDF、Excel（XLSX）、PowerPoint（PPTX）'
const fileLimits = '最多 4 个文件，单个不超过 5 MiB，合计不超过 12 MiB，文档提取文字合计不超过 64 KiB。'
export const documentHint = '支持 ' + documentFormats + ' 文档。' + fileLimits
export const fileHint = '支持静态 JPEG、PNG、WebP 图片和 ' + documentFormats + ' 文档。' + fileLimits

export type ImageRef = { type: 'image'; file_id: string }
export type ImageSource = ImageRef | { type: 'image'; url: string }
export type AttachmentRef = ImageRef | { type: 'document'; file_id: string }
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

export type ChatAttachment = ChatImage | ChatDocument

function sizeError(files: Pick<File, 'size'>[], images: boolean) {
  if (files.length > maxAttachments) return images ? '每次最多发送 4 张图片，请减少本次选择的数量。' : '每次最多发送 4 个文件。'
  if (files.some(file => !file.size || file.size > 5 * MiB)) return images
    ? '图片不能为空，单张不能超过 5 MiB。' : '文件不能为空，单个不能超过 5 MiB。'
  if (files.reduce((sum, file) => sum + file.size, 0) > 12 * MiB) return '文件总大小不能超过 12 MiB，请先压缩或移除文件。'
  return ''
}

export function imageSelectionError(files: Pick<File, 'size' | 'type'>[]) {
  if (files.some(file => !imageFormats.includes(file.type))) return '请选择静态 JPEG、PNG 或 WebP 图片。'
  return sizeError(files, true)
}

export function documentFile(file: Pick<File, 'name'>) {
  const name = file.name.toLowerCase()
  return documentExtensions.some(ext => name.endsWith(ext))
}

export function fileSelectionError(files: Pick<File, 'name' | 'type' | 'size'>[]) {
  if (files.some(file => !documentFile(file) && !imageFormats.includes(file.type))) return fileHint
  return sizeError(files, false)
}

export function documentTextError(files: ChatAttachment[]) {
  const size = files.reduce((sum, item) => item.type === 'document' ? sum + item.text_bytes : sum, 0)
  return size > 64 * 1024 ? '文档提取文字合计超过 64 KiB，请移除文件或分次发送。' : ''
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

function isChatDocument(item: ChatAttachment): item is ChatDocument {
  return item?.type === 'document' && validMetadata(item) && typeof item.name === 'string' && !!item.name &&
    Number.isSafeInteger(item.text_bytes) && item.text_bytes >= 0
}

// Never trust a path, executable suffix, control character or bidi override
// as the download name, even if the upstream metadata is malformed.
export function documentName(name: string) {
  const clean = name.replace(/^.*[\\/]/, '').replace(/[\p{Cc}\p{Cf}<>:"|?*]/gu, '').trim()
  return documentFile({ name: clean }) && !clean.startsWith('.') ? clean : '文档'
}

export function validAttachments(files?: ChatAttachment[], documents = true) {
  return files === undefined || (Array.isArray(files) && files.length <= maxAttachments &&
    files.every(file => isChatImage(file) || (documents && isChatDocument(file))))
}

// Only send the ordered, opaque references. Never repeat metadata, browser URLs or local file names.
export function attachmentRefs(files?: AttachmentRef[]): AttachmentRef[] | undefined {
  return files?.length ? files.map(({ type, file_id }) => ({ type, file_id })) : undefined
}

export function sameAttachments(a?: AttachmentRef[], b?: AttachmentRef[]) {
  return validRefs(a) && validRefs(b) && (a?.length ?? 0) === (b?.length ?? 0) &&
    (!a || a.every((item, index) => item.type === b?.[index]?.type && item.file_id === b[index].file_id))
}

function validRefs(rows?: AttachmentRef[]) {
  return rows === undefined || Array.isArray(rows) && rows.every(row =>
    (row?.type === 'image' || row?.type === 'document') && validID(row.file_id))
}

export function requireImageRefs(files?: AttachmentRef[]): ImageRef[] | undefined {
  return files?.map(item => {
    if (item.type !== 'image') throw new Error('此入口只接收图片。')
    return item
  })
}

export function attachmentTitle(files?: AttachmentRef[]) {
  if (!files?.length) return ''
  return files.some(item => item.type === 'document') ? '文件对话（' + files.length + ' 个）' : '图片对话（' + files.length + ' 张）'
}

// Draft editors can be configured before a workspace enables uploads.
// Published apps expose the effective capability in their own catalogs.
export async function getChatImagesEnabled(workspace: string, signal: AbortSignal): Promise<boolean> {
  const { data: { status, data } } = await api.get<ApiResponse<{ chat_images_enabled?: boolean }>>(
    '/v1/workspace/' + encodeURIComponent(workspace) + '/storage/settings',
    { signal, skipSuccessToast: true, skipErrorToast: true },
  )
  if (status !== 0 || !data || typeof data !== 'object' || Array.isArray(data) ||
      (data.chat_images_enabled !== undefined && typeof data.chat_images_enabled !== 'boolean')) {
    throw new Error('无法确认工作空间的文件输入设置。')
  }
  return data.chat_images_enabled === true
}

function uploadPath(workspace: string, app: string) {
  return '/v1/workspace/' + encodeURIComponent(workspace) + '/apps/' + encodeURIComponent(app) + '/attachments'
}

const options = { skipSuccessToast: true, skipErrorToast: true, timeout: 60000 }

export async function uploadChatAttachment(workspace: string, app: string, origin: 'debug' | 'plaza', file: File, signal: AbortSignal, digest?: string) {
  const isDocument = documentFile(file)
  if (origin !== 'plaza' && isDocument) throw new Error('仅在广场支持上传文档。')
  const path = uploadPath(workspace, app)
  const validReceipt = (item: ChatAttachment) =>
    (isDocument ? isChatDocument(item) : isChatImage(item)) && item.size_bytes === file.size && !item.expired
  const sha256 = digest ?? await fileDigest(file, signal)
  signal.throwIfAborted()
  try {
    const { data } = await api.post<ApiResponse<{ attachment: ChatAttachment | null }>>(
      path + '/check-upload', {
        origin, sha256, name: isDocument ? file.name : '', size_bytes: file.size, mime_type: file.type,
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
    ...options, timeout: isDocument ? 90000 : options.timeout, signal, headers: { 'Content-Type': 'multipart/form-data' },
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
  const expected = item.type === 'document' ? 'application/octet-stream' : item.mime_type
  if (data.type !== expected || data.size !== item.size_bytes) throw new Error('无法读取此文件')
  return data
}
