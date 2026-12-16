import { useEffect, useRef, useState } from 'react'
import { Link } from 'react-router-dom'
import { isAxiosError } from 'axios'
import { CloudUpload, FileText } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { getFileSettings, type FileSettings } from '@/api/files'
import { formatFileSize } from '@/utils/fileSize'
import { datasetFileAccept, uploadDatasetFile, type UploadStorage } from '@/api/datasetUpload'

interface Props {
  workspaceId: string
  storage: UploadStorage | null
  onChange: (storage: UploadStorage | null) => void
  disabled?: boolean
  autoFocus?: boolean
}

export default function DatasetFileUpload({ workspaceId, storage, onChange, disabled, autoFocus }: Props) {
  const [isDragOver, setIsDragOver] = useState(false)
  const [uploadingName, setUploadingName] = useState('')
  const [progress, setProgress] = useState<number | null>(null)
  const [error, setError] = useState('')
  const [archived, setArchived] = useState(false)
  const [settings, setSettings] = useState<FileSettings | null>()
  const initialSettings = useRef<AbortController | null>(null)
  const upload = useRef<AbortController | null>(null)
  const busy = disabled || !!uploadingName

  useEffect(() => {
    const controller = new AbortController()
    initialSettings.current = controller
    setUploadingName('')
    setError('')
    setSettings(undefined)
    getFileSettings(workspaceId, controller.signal).then(
      result => { if (!controller.signal.aborted) setSettings(result) },
      () => { if (!controller.signal.aborted) setSettings(null) },
    )
    return () => {
      controller.abort()
      upload.current?.abort()
      upload.current = null
    }
  }, [workspaceId])

  const select = async (file: File | null) => {
    if (disabled || upload.current) return
    onChange(null)
    setProgress(null)
    setError('')
    setArchived(false)
    if (!file) return

    const controller = new AbortController()
    initialSettings.current?.abort()
    upload.current = controller
    setSettings(undefined)
    setUploadingName(file.name)
    try {
      const result = await uploadDatasetFile(workspaceId, file, setProgress, controller.signal, setSettings)
      if (!controller.signal.aborted) onChange(result)
    } catch (err) {
      if (!controller.signal.aborted) {
        setSettings(latest => latest ?? null)
        setArchived(isAxiosError(err) && err.response?.data?.code === 'UPLOAD_ARCHIVED')
        setError(getApiErrorMessage(err, '上传失败，请重新上传。'))
      }
    } finally {
      if (upload.current === controller) {
        upload.current = null
        setUploadingName('')
      }
    }
  }

  return (
    <>
      <div className="kb-upload">
        <div
          className={`kb-upload-dropzone ${isDragOver ? 'drag-over' : ''}`}
          onDragOver={(e) => {
            e.preventDefault()
            setIsDragOver(!busy)
          }}
          onDragLeave={() => setIsDragOver(false)}
          onDrop={(e) => {
            e.preventDefault()
            setIsDragOver(false)
            if (busy || !e.dataTransfer.files.length) return
            if (e.dataTransfer.files.length > 1) {
              void select(null)
              setError('请一次上传一个文件。')
              return
            }
            void select(e.dataTransfer.files[0])
          }}
        >
          {storage || uploadingName ? <FileText size={34} /> : <CloudUpload size={36} />}
          <input
            type="file"
            accept={datasetFileAccept}
            onChange={(e) => {
              const file = e.target.files?.[0]
              e.target.value = ''
              if (file) void select(file)
            }}
            disabled={busy}
            aria-label="选择文档"
            aria-describedby="kb-upload-hint"
            autoFocus={autoFocus}
          />
          <div className="kb-upload-title-row">
            <span className="kb-upload-title">
              {storage?.name || uploadingName || '拖拽文件到此处，或点击选择文件'}
            </span>
            {storage && (
              <button
                type="button"
                className="kb-upload-remove"
                disabled={disabled}
                onClick={() => void select(null)}
                aria-label="移除文件"
              >
                ×
              </button>
            )}
          </div>
          {storage ? (
            <div className="kb-upload-meta" role="status">
              <span>{storage.reused ? '内容相同，已复用原文件' : '已上传'} · {formatFileSize(storage.file_size)}</span>
              <span>{storage.extension.toUpperCase()}</span>
            </div>
          ) : (
            <span className="kb-upload-hint">
              PDF、DOC / DOCX、PPTX、XLSX、CSV、TXT、Markdown
              <br />
              PNG、JPG / JPEG、TIF / TIFF、BMP、WebP
              <br />
              {settings
                ? `单文件不超过 ${settings.max_file_size_mb} MiB · 分块大小 ${settings.chunk_size_mb} MiB`
                : settings === null ? '选择文件时将重新获取上传限制' : '正在获取上传限制…'}
            </span>
          )}
        </div>
      </div>
      {uploadingName && (
        <div className="kb-upload-progress" role="status">
          {progress === null ? (
            <>
              <span>正在检查重复文件…</span>
              <button type="button" className="btn-link" onClick={() => {
                upload.current?.abort()
                setSettings(latest => latest ?? null)
              }}>取消检查</button>
            </>
          ) : (
            <>
              <div className="kb-upload-bar">
                <div className="kb-upload-bar-inner" style={{ width: `${progress}%` }} />
              </div>
              <span>上传中 {progress}%</span>
            </>
          )}
        </div>
      )}
      <p className="kb-upload-hint" id="kb-upload-hint">
        文档和表格将转为可检索文本。扫描版 PDF 和图片使用 OCR 识别文字，无可识别文字时无法导入。
      </p>
      {error && (
        <div className="error-msg" role="alert">
          {error}
          {archived && <> <Link to="/files" state={{ showArchived: true }}>查看已归档文件</Link></>}
        </div>
      )}
    </>
  )
}
