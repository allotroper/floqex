import { useEffect, useLayoutEffect, useMemo, useRef, useState, useSyncExternalStore, type ClipboardEvent, type DragEvent } from 'react'
import { ArrowLeft, ArrowRight, Download, FileText, ImagePlus, LoaderCircle, Paperclip, X } from 'lucide-react'
import { createAttachmentDraft } from './attachmentDraft'
import {
  attachmentCountLimit, getChatAttachmentSettings, imageFormats, imageHint, maxImageAttachments, readAttachment,
  isImageFile, attachmentName, attachmentDownloadName, fileHint, type ChatAttachment, type ChatImage, type FileLimits,
} from '@/api/chatAttachments'
import PlazaDialog from '@/pages/PlazaDialog'
import './chat-attachments.css'

export function useDebugAttachmentAccess(workspace?: string) {
  const [access, setAccess] = useState<{ workspace: string; state: 'enabled' | 'disabled' | 'error'; fileLimits?: FileLimits }>()
  const [revision, setRevision] = useState(0)
  useEffect(() => {
    if (!workspace) return
    const request = new AbortController()
    const { signal } = request
    getChatAttachmentSettings(workspace, signal).then(({ enabled, fileLimits }) => {
      if (!signal.aborted) setAccess({ workspace, state: enabled ? 'enabled' : 'disabled', fileLimits })
    }).catch(() => {
      if (!signal.aborted) setAccess({ workspace, state: 'error' })
    })
    return () => request.abort()
  }, [workspace, revision])
  const state = workspace && access?.workspace === workspace ? access.state : undefined
  const notice = state === 'disabled'
    ? <span className="ci-hint">此工作空间未启用文件输入。可以先保存配置，启用后再上传文件。</span>
    : state === 'error' ? <span className="ci-hint" role="alert">无法确认文件输入设置。
      <button type="button" className="btn btn-secondary btn-sm" onClick={() => {
        setAccess(undefined)
        setRevision(n => n + 1)
      }}>重试</button>
    </span> : null
  return { enabled: state === 'enabled', fileLimits: state === 'enabled' ? access?.fileLimits : undefined, notice }
}

export function useAttachmentDraft(workspace: string, app: string, origin: 'debug' | 'plaza', active = true, visible = true, fileLimits?: FileLimits) {
  const draft = useMemo(() => createAttachmentDraft(workspace, app, origin, active), [workspace, app, origin, active])
  const { rows, error, notice, checking, uploading } = useSyncExternalStore(draft.subscribe, draft.snapshot, draft.snapshot)

  useLayoutEffect(() => {
    draft.setVisible(visible)
    return () => draft.setVisible(false)
  }, [draft, visible])
  useLayoutEffect(() => draft.setFileLimits(fileLimits), [draft, fileLimits])

  function dropZone(disabled: boolean, select: (files: File[]) => void = draft.append) {
    return {
      onDragOver(event: DragEvent) {
        if (event.dataTransfer.types.includes('Files')) event.preventDefault()
      },
      onDrop(event: DragEvent) {
        if (!event.dataTransfer.files.length) return
        event.preventDefault()
        if (!disabled) void select(Array.from(event.dataTransfer.files))
      },
      onPaste(event: ClipboardEvent) {
        if (!event.clipboardData.files.length) return
        event.preventDefault()
        if (!disabled) void select(Array.from(event.clipboardData.files))
      },
    }
  }

  const receipts = rows.flatMap(row => row.receipt ? [row.receipt] : [])
  return { ...draft, rows, receipts, error, notice, checking, uploading, dropZone, fileLimits,
    blocked: checking || uploading || !!error, retryAction: origin === 'plaza' ? '发送' : '运行' }
}

function Thumbnail({ src, label }: { src: string; label: string }) {
  const [open, setOpen] = useState(false)
  return <>
    <button type="button" className="ci-thumb" aria-label={'预览' + label} onClick={() => setOpen(true)}>
      <img src={src} alt={label} />
    </button>
    {open && <PlazaDialog label={label} className="ci-lightbox" onDismiss={() => setOpen(false)}>
      <img src={src} alt={label} />
      <button type="button" aria-label="关闭图片预览" onClick={() => setOpen(false)}><X size={20} /></button>
    </PlazaDialog>}
  </>
}

function DocumentSummary({ name, bytes, status }: { name: string; bytes: number; status?: string }) {
  return <div className="ci-doc-summary">
    <FileText size={21} aria-hidden />
    <span><b title={name} dir="auto">{name}</b>
      <small>{status || (bytes < 1024 ? bytes + ' B' : bytes < 1048576
        ? Math.ceil(bytes / 1024) + ' KiB' : (bytes / 1048576).toFixed(1) + ' MiB')}</small>
    </span>
  </div>
}

export default function ChatAttachments({ draft, disabled: busy, canAdd = true, images = true, files = false, previewOnly = false, onFiles = draft.append, rows = draft.rows, single = false, showFields = false, showStatus = true, pickerLabel }: {
  draft: ReturnType<typeof useAttachmentDraft>
  disabled: boolean
  canAdd?: boolean
  images?: boolean
  files?: boolean
  previewOnly?: boolean
  onFiles?: (files: File[]) => void
  rows?: ReturnType<typeof useAttachmentDraft>['rows']
  single?: boolean
  showFields?: boolean
  showStatus?: boolean
  pickerLabel?: string
}) {
  const input = useRef<HTMLInputElement>(null)
  const disabled = busy || draft.checking
  const totalMax = attachmentCountLimit(draft.fileLimits)
  const max = single ? 1 : attachmentCountLimit(draft.fileLimits, files)
  const imagesFull = !files && draft.rows.filter(row => isImageFile(row.file)).length >= maxImageAttachments
  const pickerDisabled = disabled || draft.rows.length >= totalMax || rows.length >= max || imagesFull
  const hint = single ? '最多 1 个附件。' : files ? fileHint(draft.fileLimits) : imageHint(draft.fileLimits)
  const selectedText = pickerLabel ? `已选 ${rows.length} 个` : `${rows.length} / ${max}`
  const emptyText = pickerLabel ? '可拖拽或粘贴' : `可拖拽或粘贴，最多 ${max} ${files ? '个附件' : '张图片'}`
  const pickerHint = pickerLabel && !single ? undefined : hint
  return <div className="ci-picker">
    {rows.length > 0 && <div className="ci-strip">
      {rows.map((row, index) => {
        const doc = !isImageFile(row.file)
        const number = '第 ' + (index + 1) + (doc ? ' 个文件' : ' 张图片')
        const move = (to: number) => draft.move(draft.rows.indexOf(row), draft.rows.indexOf(rows[to]))
        return <div className={doc ? 'ci-draft ci-doc' : 'ci-draft'} key={row.id}>
          {doc ? <DocumentSummary name={attachmentName(row.file.name)} bytes={row.file.size}
            status={draft.uploading && !row.error && !row.receipt ? '正在检查或上传…' : undefined} /> :
            row.url && <Thumbnail src={row.url} label={number} />}
          {showFields && row.field && <span className="ci-field-name" title={row.field}>{row.field}</span>}
          <button type="button" className="ci-remove" aria-label={'移除' + number} title="移除" disabled={disabled}
            onClick={() => draft.remove(row)}><X size={13} /></button>
          <div className="ci-controls">
            {rows.length > 1 && <button type="button" aria-label={'前移' + number} disabled={disabled || index === 0}
              onClick={() => move(index - 1)}><ArrowLeft size={13} /></button>}
            {draft.uploading && !row.error && !row.receipt
              ? row.progress === undefined
                ? <LoaderCircle className="ci-spin" size={14} aria-label="准备附件中" />
                : <span className="ci-upload-percent" role="progressbar" aria-label={number + '上传进度'}
                  aria-valuenow={row.progress} aria-valuetext={row.progress === 100 ? '已传输，等待服务端确认' : row.progress + '%'}
                  title={row.progress === 100 ? '已传输，等待服务端确认' : undefined}>{row.progress}%</span>
              : index + 1}
            {rows.length > 1 && <button type="button" aria-label={'后移' + number} disabled={disabled || index === rows.length - 1}
              onClick={() => move(index + 1)}><ArrowRight size={13} /></button>}
          </div>
        </div>
      })}
    </div>}
    {showStatus && draft.uploading && <div className="ci-progress" role="status">
      正在准备附件 {draft.receipts.length}/{draft.rows.length}
      <button type="button" onClick={draft.cancel}>取消准备</button>
    </div>}
    {showStatus && draft.checking && <div className="ci-progress" role="status">
      正在检查附件
      <button type="button" onClick={draft.cancel}>取消检查</button>
    </div>}
    {showStatus && draft.notice && <div className="ci-hint" role="status">{draft.notice}</div>}
    {canAdd && !previewOnly && <>
      <input ref={input} type="file" hidden aria-label={pickerLabel} multiple={!single} accept={!files && images ? imageFormats.join(',') : undefined} disabled={pickerDisabled}
        onChange={event => { void onFiles(Array.from(event.target.files ?? [])); event.target.value = '' }} />
      <button type="button" className="ci-add" aria-label={pickerLabel} disabled={pickerDisabled}
        title={pickerHint} onClick={() => input.current?.click()}>
        {pickerLabel ? <Paperclip size={16} aria-hidden /> : <ImagePlus size={16} aria-hidden />}
        {pickerLabel ? (files ? '选择文件' : '选择图片') : (files ? '添加文件' : '添加图片')}
      </button>
      <span className="ci-hint" title={pickerHint}>{rows.length ? selectedText : emptyText}
        {!pickerLabel && !draft.uploading && rows.some(row => !row.receipt) && ' · 运行时上传'}</span>
    </>}
    {rows.map((row, index) => row.error && <div role="alert" key={row.id}>
      第 {index + 1} 项 · {row.error} 再次点击「{draft.retryAction}」重试。
    </div>)}
    {showStatus && draft.error && <div role="alert">{draft.error} <button type="button" onClick={draft.dismiss}>知道了</button></div>}
  </div>
}

function useExpired(file: ChatAttachment) {
  const [expired, setExpired] = useState(false)
  const deadline = file.expires_at
  useEffect(() => {
    let timer: number
    function check() {
      const left = deadline - Date.now()
      setExpired(left <= 0)
      if (left > 0) timer = window.setTimeout(check, Math.min(left, 2_147_483_647))
    }
    check()
    return () => window.clearTimeout(timer)
  }, [deadline])
  return file.expired || expired || deadline <= Date.now()
}

function SavedDocument({ workspace, app, file }: { workspace: string; app: string; file: Exclude<ChatAttachment, ChatImage> }) {
  const unavailable = useExpired(file)
  const request = useRef<AbortController>()
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState(false)
  const name = attachmentName(file.name)
  useEffect(() => () => request.current?.abort(), [workspace, app, file.file_id, unavailable])
  async function download() {
    if (request.current || unavailable) return
    const controller = new AbortController()
    request.current = controller
    setBusy(true)
    setFailed(false)
    try {
      const blob = await readAttachment(workspace, app, file, controller.signal)
      if (controller.signal.aborted) return
      const link = document.createElement('a')
      const url = URL.createObjectURL(blob)
      try {
        link.href = url
      link.download = attachmentDownloadName(file.name)
        link.click()
      } finally {
        window.setTimeout(() => URL.revokeObjectURL(url), 1000)
      }
    } catch {
      if (!controller.signal.aborted) setFailed(true)
    } finally {
      request.current = undefined
      if (!controller.signal.aborted) setBusy(false)
    }
  }
  return <div className="ci-saved ci-doc">
    <DocumentSummary name={name} bytes={file.size_bytes} status={unavailable ? '文件已过期' : failed ? '下载失败，请重试' : undefined} />
    {!unavailable && <button type="button" aria-label={'下载 ' + name} title="下载文件" disabled={busy} onClick={() => void download()}>
      {busy ? <LoaderCircle className="ci-spin" size={16} /> : <Download size={16} />}
    </button>}
  </div>
}

function SavedImage({ workspace, app, image, index }: { workspace: string; app: string; image: ChatImage; index: number }) {
  const [src, setSrc] = useState('')
  const [failed, setFailed] = useState(false)
  const [retry, setRetry] = useState(0)
  const element = useRef<HTMLDivElement>(null)
  const unavailable = useExpired(image)
  const { file_id, mime_type, size_bytes } = image
  useEffect(() => {
    if (unavailable) return
    const controller = new AbortController()
    let url: string | undefined
    let loading = false
    function load() {
      if (loading || controller.signal.aborted) return
      loading = true
      readAttachment(workspace, app, { type: 'image', file_id, mime_type, size_bytes }, controller.signal).then(blob => {
        if (!controller.signal.aborted) {
          url = URL.createObjectURL(blob)
          setSrc(url)
        }
      }).catch(() => { if (!controller.signal.aborted) setFailed(true) })
    }
    const observer = new IntersectionObserver(entries => {
      if (entries.some(entry => entry.isIntersecting)) {
        observer.disconnect()
        load()
      }
    }, { rootMargin: '120px' })
    observer.observe(element.current!)
    return () => {
      observer.disconnect()
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [workspace, app, file_id, mime_type, size_bytes, retry, unavailable])
  const label = '第 ' + (index + 1) + ' 张图片'
  return <div className="ci-saved" ref={element}>
    {unavailable ? <span>{label}已过期</span> : failed ?
      <button type="button" aria-label={'重试加载' + label} onClick={() => { setFailed(false); setRetry(n => n + 1) }}>加载失败<br />重试</button>
      : src ? <Thumbnail src={src} label={label} /> : <span>{label}</span>}
  </div>
}

export function AttachmentHistory({ workspace, app, attachments }: { workspace: string; app: string; attachments?: ChatAttachment[] }) {
  if (!attachments?.length) return null
  return <div className="ci-strip" aria-label="消息附件">{attachments.map((file, index) => {
    const key = workspace + ':' + app + ':' + file.file_id + ':' + index
    return file.type !== 'image'
      ? <SavedDocument key={key} workspace={workspace} app={app} file={file} />
      : <SavedImage key={key} workspace={workspace} app={app} image={file} index={index} />
  })}
  </div>
}
