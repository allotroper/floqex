import { useEffect, useRef, useState, type DragEvent, type FormEvent } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  ArrowLeft, CheckCircle2, CircleAlert, Image as ImageIcon, ImagePlus, LoaderCircle,
  Pencil, Trash2, UploadCloud,
} from 'lucide-react'
import { checkDatasetImage, imageAccept, type DatasetProfile } from '@/api/datasetImages'
import ConfirmDialog from '@/components/ConfirmDialog'
import { formatFileSize } from '@/utils/fileSize'
import ImageDraftEditor from './ImageDraftEditor'
import { uploadDraftBatch, type ImageUploadDraft } from './uploadDraftBatch'
import './image-dataset-upload.css'

type Stage = 'draft' | 'uploading' | 'result'

const rowStatus: Record<ImageUploadDraft['status'], string> = {
  draft: '等待上传',
  uploading: '上传中',
  registering: '正在提交索引',
  submitted: '已上传',
  failed: '未完成',
}

function DraftThumbnail({ file }: { file: File }) {
  const [url, setURL] = useState('')
  const [broken, setBroken] = useState(false)
  useEffect(() => {
    const source = URL.createObjectURL(file)
    setURL(source)
    return () => URL.revokeObjectURL(source)
  }, [file])
  return <div className="image-upload-thumb">
    {url && !broken ? <img src={url} alt="" decoding="async" onError={() => setBroken(true)} />
      : <ImageIcon size={22} strokeWidth={1.6} aria-hidden />}
  </div>
}

function StagedImage({ row, stage, edit, remove }: {
  row: ImageUploadDraft
  stage: Stage
  edit: () => void
  remove: () => void
}) {
  const showProgress = stage !== 'draft'
  return <li className="image-upload-row" data-status={row.status}>
    <DraftThumbnail key={`${row.file.name}:${row.edited ? row.file.lastModified : 'original'}`} file={row.file} />
    <div className="image-upload-row-main">
      <strong title={row.file.name}>{row.file.name}</strong>
      <div className="image-upload-row-meta">
        <span>{formatFileSize(row.file.size)}</span>
        {row.edited && <span>已编辑</span>}
      </div>
      {showProgress && <div className="image-upload-file-progress">
        <progress value={row.progress} max={100} aria-label={`${row.file.name} 的上传进度`} />
        <span>{row.progress}%</span>
      </div>}
      {row.error && <small className="image-upload-row-error">{row.error}</small>}
    </div>
    {showProgress
      ? <span className="image-upload-row-status">
        {row.status === 'submitted' && <CheckCircle2 size={15} aria-hidden />}
        {row.status === 'failed' && <CircleAlert size={15} aria-hidden />}
        {(row.status === 'uploading' || row.status === 'registering') && <LoaderCircle className="image-upload-spin" size={15} aria-hidden />}
        {rowStatus[row.status]}
      </span>
      : <div className="image-upload-row-actions">
        <button type="button" className="btn btn-secondary" onClick={edit} aria-label={`编辑 ${row.file.name}`}>
          <Pencil size={14} aria-hidden />编辑
        </button>
        <button type="button" className="btn btn-secondary image-upload-remove" onClick={remove} aria-label={`移除 ${row.file.name}`}>
          <Trash2 size={15} aria-hidden />
        </button>
      </div>}
  </li>
}

export default function ImageDatasetUpload({ workspaceId, dataset }: { workspaceId: string; dataset: DatasetProfile }) {
  const datasetId = dataset.id
  const navigate = useNavigate()
  const galleryPath = `/workspaces/${workspaceId}/datasets/${datasetId}`
  const [rows, setRows] = useState<ImageUploadDraft[]>([])
  const [stage, setStage] = useState<Stage>('draft')
  const [editing, setEditing] = useState<string | null>(null)
  const [selectionError, setSelectionError] = useState('')
  const [batchError, setBatchError] = useState('')
  const [dragging, setDragging] = useState(false)
  const [confirmLeave, setConfirmLeave] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const draftID = useRef(0)
  const request = useRef<AbortController | null>(null)
  const dragDepth = useRef(0)
  const summary = useRef<HTMLDivElement>(null)

  useEffect(() => () => request.current?.abort(), [])
  useEffect(() => { if (stage === 'result') summary.current?.focus() }, [stage])

  const editedRow = rows.find(row => row.id === editing)
  const submitted = rows.filter(row => row.status === 'submitted')
  const failed = rows.filter(row => row.status === 'failed')
  const indexing = submitted.some(row => !row.indexStatus || row.indexStatus === 'pending' || row.indexStatus === 'indexing')
  const totalBytes = rows.reduce((total, row) => total + row.file.size, 0)

  function add(files: FileList | null) {
    if (stage !== 'draft' || request.current || !files?.length) return
    const valid: ImageUploadDraft[] = []
    const rejected: string[] = []
    for (const file of Array.from(files)) {
      const message = checkDatasetImage(file)
      if (message) rejected.push(`${file.name} · ${message}`)
      else valid.push({ id: String(++draftID.current), file, status: 'draft', progress: 0 })
    }
    setSelectionError(rejected.join('\n'))
    setRows(rows => [...rows, ...valid])
  }

  function dragEnter(event: DragEvent<HTMLElement>) {
    if (!event.dataTransfer.types.includes('Files')) return
    event.preventDefault()
    if (stage === 'draft') {
      dragDepth.current++
      setDragging(true)
    }
  }

  function dragOver(event: DragEvent<HTMLElement>) {
    if (!event.dataTransfer.types.includes('Files')) return
    event.preventDefault()
    event.dataTransfer.dropEffect = stage === 'draft' ? 'copy' : 'none'
  }

  function drop(event: DragEvent<HTMLElement>) {
    if (!event.dataTransfer.types.includes('Files') && !event.dataTransfer.files.length) return
    event.preventDefault()
    dragDepth.current = 0
    setDragging(false)
    add(event.dataTransfer.files)
  }

  async function upload(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (request.current || editing || !rows.some(row => row.status !== 'submitted')) return
    const controller = new AbortController()
    request.current = controller
    setBatchError('')
    setSelectionError('')
    setStage('uploading')
    try {
      await uploadDraftBatch(rows, workspaceId, datasetId, controller.signal, (id, changes) => {
        setRows(current => current.map(row => row.id === id ? { ...row, ...changes } : row))
      })
    } catch {
      if (!controller.signal.aborted) setBatchError('上传未完成，请重试未提交的图片。')
    } finally {
      if (request.current === controller) request.current = null
      if (!controller.signal.aborted) setStage('result')
    }
  }

  function leave() {
    if (request.current) return
    if (rows.some(row => row.status !== 'submitted')) {
      setConfirmLeave(true)
      return
    }
    navigate(galleryPath, { replace: true })
  }

  const allSubmitted = submitted.length === rows.length
  const resultMessage = allSubmitted
    ? (indexing ? '上传成功，正在建立索引' : '上传成功')
    : submitted.length ? `已上传 ${submitted.length} 张，${rows.length - submitted.length} 张未完成` : '图片上传未完成'

  return <div className="page image-upload-page" onDragOver={dragOver} onDrop={drop}>
    <button type="button" className="image-upload-back" disabled={stage === 'uploading'} onClick={leave}>
      <ArrowLeft size={15} aria-hidden />{dataset.name}
    </button>
    <header className="image-upload-heading">
      <span className="image-upload-heading-icon"><ImagePlus size={25} aria-hidden /></span>
      <div>
        <h1>{stage === 'result' ? '上传结果' : '添加图片'}</h1>
        {stage === 'draft' && <p>选图后可以裁剪、旋转或移除。点击「确定上传」后才会发送文件。</p>}
        {stage === 'uploading' && <p>每张图片上传完成后，会提交到知识库建立索引。</p>}
      </div>
    </header>

    <form className="image-upload-panel" data-stage={stage} onSubmit={event => void upload(event)}>
      <input ref={input} hidden multiple accept={imageAccept} type="file" aria-label="选择要暂存的图片"
        disabled={stage !== 'draft'} onChange={event => {
          add(event.currentTarget.files)
          event.currentTarget.value = ''
        }} />
      <div className="image-upload-toolbar">
        <div>
          <h2>{stage === 'draft' ? '待上传图片' : '图片上传明细'}</h2>
          <span>{rows.length} 张{rows.length ? ` · ${formatFileSize(totalBytes)}` : ''}</span>
        </div>
        {stage === 'draft' && rows.length > 0 && <button type="button" className="btn btn-secondary" onClick={() => input.current?.click()}>
          <ImagePlus size={16} aria-hidden />继续选择
        </button>}
        {stage === 'uploading' && <span className="image-upload-live" role="status">
          <LoaderCircle className="image-upload-spin" size={16} aria-hidden />
          已处理 {submitted.length + failed.length} / {rows.length}
        </span>}
      </div>

      {stage === 'result' && <div className="image-upload-summary" data-success={allSubmitted}
        role={allSubmitted ? 'status' : 'alert'} tabIndex={-1} ref={summary}>
        {allSubmitted ? <CheckCircle2 size={21} aria-hidden /> : <CircleAlert size={21} aria-hidden />}
        <div>
          <strong>{resultMessage}</strong>
          <p>{allSubmitted
            ? '返回知识库后可查看每张图片的索引状态。'
            : '可重试未完成的图片，已提交的图片会保留。'}</p>
        </div>
      </div>}
      {(selectionError || batchError) && <p className="error-msg image-upload-error" role="alert">{selectionError || batchError}</p>}

      {stage === 'draft' && <button type="button" className="image-upload-drop" data-expanded={rows.length === 0} data-dragging={dragging}
        onClick={() => input.current?.click()} onDragEnter={dragEnter}
        onDragLeave={() => { if (--dragDepth.current <= 0) { dragDepth.current = 0; setDragging(false) } }}>
        <span className="image-upload-drop-icon"><UploadCloud size={rows.length ? 20 : 30} strokeWidth={1.7} aria-hidden /></span>
        <span>
          <strong>拖入图片或点击选择</strong>
          <small>支持 JPEG、PNG 和 WebP，单张最多 5 MiB。待上传图片只保留在此页面。</small>
        </span>
      </button>}

      {rows.length > 0 && <ul className="image-upload-list" aria-label={stage === 'draft' ? '待上传图片列表' : '各图片上传进度'}>
        {rows.map(row => <StagedImage key={row.id} row={row} stage={stage}
          edit={() => setEditing(row.id)}
          remove={() => setRows(current => current.filter(candidate => candidate.id !== row.id))} />)}
      </ul>}

      <footer className="image-upload-footer">
        {stage === 'draft' && <>
          <button type="button" className="btn btn-secondary" onClick={leave}>取消</button>
          <button type="submit" className="btn btn-primary" disabled={!rows.length}>
            <UploadCloud size={17} aria-hidden />确定上传
          </button>
        </>}
        {stage === 'uploading' && <button type="button" className="btn btn-primary" disabled>
          <LoaderCircle size={17} className="image-upload-spin" aria-hidden />上传中…
        </button>}
        {stage === 'result' && <>
          {!allSubmitted && <button type="submit" className="btn btn-secondary">重试未完成的图片</button>}
          <button type="button" className="btn btn-primary" onClick={leave}>返回知识库</button>
        </>}
      </footer>
    </form>
    {editedRow && <ImageDraftEditor key={editedRow.id} file={editedRow.file} onClose={() => setEditing(null)} onApply={file => {
      if (file !== editedRow.file) setRows(current => current.map(row => row.id === editedRow.id ? { ...row, file, edited: true } : row))
      setEditing(null)
    }} />}
    <ConfirmDialog open={confirmLeave} title="离开图片上传页"
      description={submitted.length
        ? '未提交的图片和编辑内容会被清空。已上传到知识库的图片将保留。'
        : '尚未上传的图片和编辑内容会被清空。'}
      variant="danger" confirmText="离开" cancelText="继续编辑"
      onCancel={() => setConfirmLeave(false)} onConfirm={() => navigate(galleryPath, { replace: true })} />
  </div>
}
