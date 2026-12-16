import { useEffect, useRef, useState } from 'react'
import { CloudUpload, FileText } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { datasetFileAccept, uploadDatasetFile, type UploadStorage } from '@/api/datasetUpload'

interface Props {
  workspaceId: string
  storage: UploadStorage | null
  onChange: (storage: UploadStorage | null) => void
  disabled?: boolean
  autoFocus?: boolean
}

function formatFileSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} bytes`
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`
}

export default function DatasetFileUpload({ workspaceId, storage, onChange, disabled, autoFocus }: Props) {
  const [isDragOver, setIsDragOver] = useState(false)
  const [uploadingName, setUploadingName] = useState('')
  const [progress, setProgress] = useState(0)
  const [error, setError] = useState('')
  const upload = useRef<AbortController | null>(null)
  const busy = disabled || !!uploadingName

  useEffect(() => () => upload.current?.abort(), [workspaceId])

  const select = async (file: File | null) => {
    if (disabled || upload.current) return
    onChange(null)
    setProgress(0)
    setError('')
    if (!file) return

    const controller = new AbortController()
    upload.current = controller
    setUploadingName(file.name)
    try {
      const result = await uploadDatasetFile(workspaceId, file, setProgress, controller.signal)
      if (!controller.signal.aborted) onChange(result)
    } catch (err) {
      if (!controller.signal.aborted) setError(getApiErrorMessage(err, '上传失败，请重新上传。'))
    } finally {
      upload.current = null
      setUploadingName('')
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
              <span>已上传 · {formatFileSize(storage.file_size)}</span>
              <span>{storage.extension.toUpperCase()}</span>
            </div>
          ) : (
            <span className="kb-upload-hint">
              PDF、DOC / DOCX、PPTX、XLSX、CSV、TXT、Markdown
              <br />
              PNG、JPG / JPEG、TIF / TIFF、BMP、WebP · 单文件不超过 20 MB
            </span>
          )}
        </div>
      </div>
      {uploadingName && (
        <div className="kb-upload-progress" role="status">
          <div className="kb-upload-bar">
            <div className="kb-upload-bar-inner" style={{ width: `${progress}%` }} />
          </div>
          <span>上传中 {progress}%</span>
        </div>
      )}
      <p className="kb-upload-hint" id="kb-upload-hint">
        文档和表格将转为可检索文本。扫描版 PDF 和图片使用 OCR 识别文字，无可识别文字时无法导入。
      </p>
      {error && <div className="error-msg" role="alert">{error}</div>}
    </>
  )
}
