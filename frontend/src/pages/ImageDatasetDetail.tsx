import { useEffect, useId, useRef, useState } from 'react'
import { Link, useLocation, useNavigate } from 'react-router-dom'
import {
  ArrowLeft, CircleAlert, Cpu, Grid2X2, ImagePlus, Images, List, LoaderCircle, Maximize2,
  Pause, Play, RotateCcw, Search, Trash2, UploadCloud, X,
} from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { datasetImages, type DatasetImage, type DatasetProfile } from '@/api/datasetImages'
import ConfirmDialog from '@/components/ConfirmDialog'
import Pagination from '@/components/Pagination'
import { formatFileSize } from '@/utils/fileSize'
import GalleryActions from './image-dataset/GalleryActions'
import GalleryPicture, { type GalleryScope } from './image-dataset/GalleryPicture'
import ImageHitTest from './image-dataset/ImageHitTest'
import './dataset-images.css'

type Page = { images: DatasetImage[]; total: number; page_size: number }
type DeleteTarget = { kind: 'dataset' } | { kind: 'image'; image: DatasetImage }

const statusLabels = {
  pending: '等待索引',
  indexing: '正在索引',
  ready: '可检索',
  failed: '索引失败',
  disabled: '已禁用',
} as const

const imageFormats: Record<string, string> = {
  'image/jpeg': 'JPEG',
  'image/png': 'PNG',
  'image/webp': 'WebP',
}

function fileDetails(image: DatasetImage) {
  const format = imageFormats[image.mime_type ?? '']
  const size = typeof image.size_bytes === 'number' && Number.isFinite(image.size_bytes) && image.size_bytes > 0
    ? formatFileSize(image.size_bytes) : ''
  return [format, size].filter(Boolean).join(' · ')
}

function GalleryPreview({ scope, picture, close }: { scope: GalleryScope; picture: DatasetImage; close: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const title = useId()
  const details = fileDetails(picture)
  useEffect(() => {
    const element = dialog.current
    const trigger = document.activeElement
    element?.showModal()
    return () => {
      element?.close()
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus()
    }
  }, [])
  return <dialog ref={dialog} className="dataset-picture-dialog" aria-labelledby={title}
    onCancel={event => { event.preventDefault(); close() }}
    onClick={event => { if (event.target === event.currentTarget) close() }}
    onKeyDown={event => event.stopPropagation()}>
    <header>
      <div>
        <h2 id={title}>{picture.name}</h2>
        {details && <p>{details}</p>}
      </div>
      <button type="button" className="dataset-gallery-icon-button" aria-label="关闭原图预览" onClick={close}>
        <X size={20} aria-hidden />
      </button>
    </header>
    <div className="dataset-picture-original"><GalleryPicture scope={scope} picture={picture} thumbnail={false} /></div>
  </dialog>
}

function GalleryItem({ scope, picture, busy, openPreview, toggle, retry, remove }: {
  scope: GalleryScope
  picture: DatasetImage
  busy: boolean
  openPreview: () => void
  toggle: () => void
  retry: () => void
  remove: () => void
}) {
  const details = fileDetails(picture)
  const ToggleIcon = picture.enabled ? Pause : Play
  return <article className="dataset-image-card dataset-gallery-item">
    <button type="button" className="dataset-image-thumb" aria-label={`预览 ${picture.name}`} onClick={openPreview}>
      <GalleryPicture scope={scope} picture={picture} thumbnail />
      <span className="dataset-image-expand" aria-hidden><Maximize2 size={15} /></span>
    </button>
    <div className="dataset-gallery-item-body">
      <div className="dataset-gallery-file">
        <strong title={picture.name}>{picture.name}</strong>
        {details && <small>{details}</small>}
      </div>
      <span className="dataset-image-status" data-status={picture.status}>
        {picture.status === 'indexing' ? <LoaderCircle size={12} aria-hidden /> : <span aria-hidden />}
        {statusLabels[picture.status] ?? picture.status}
      </span>
      {picture.error && <p className="dataset-image-error">{picture.error}</p>}
    </div>
    <GalleryActions label={`${picture.name}的更多操作`} disabled={busy}>
      <button type="button" onClick={toggle}><ToggleIcon size={15} aria-hidden />{picture.enabled ? '禁用检索' : '启用检索'}</button>
      {picture.status === 'failed' && picture.enabled && (
        <button type="button" onClick={retry}><RotateCcw size={15} aria-hidden />重试索引</button>
      )}
      <button type="button" className="dataset-gallery-action-danger" onClick={remove}><Trash2 size={15} aria-hidden />删除图片</button>
    </GalleryActions>
  </article>
}

export default function ImageDatasetDetail({ workspaceId, dataset }: { workspaceId: string; dataset: DatasetProfile }) {
  const datasetId = dataset.id
  const scope = { workspaceId, datasetId }
  const navigate = useNavigate()
  const location = useLocation()
  const query = new URLSearchParams(location.search)
  const view = query.get('view') === 'search' ? 'search' : 'gallery'
  query.delete('view')
  const galleryPath = { search: query.toString() }
  query.set('view', 'search')
  const searchPath = { search: query.toString() }
  const [layout, setLayout] = useState<'grid' | 'list'>('grid')
  const [listing, setListing] = useState<Page | null>(null)
  const [page, setPage] = useState(1)
  const [revision, setRevision] = useState(0)
  const [loadError, setLoadError] = useState('')
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [preview, setPreview] = useState<DatasetImage | null>(null)
  const [confirmation, setConfirmation] = useState<DeleteTarget | null>(null)
  const action = useRef<AbortController | null>(null)
  const openUpload = () => navigate('images/upload')
  const refresh = () => setRevision(value => value + 1)

  useEffect(() => () => action.current?.abort(), [])
  useEffect(() => {
    if (view !== 'gallery') return
    const controller = new AbortController()
    let timer: number | undefined
    async function load() {
      try {
        const { data } = await datasetImages.list(workspaceId, datasetId, page, controller.signal)
        if (controller.signal.aborted) return
        const next = data.data
        if (!next || !Array.isArray(next.images) || !Number.isInteger(next.page_size) || next.page_size < 1 ||
          !Number.isInteger(next.total) || next.total < 0) throw new Error('图片列表返回异常')
        const last = Math.max(1, Math.ceil(next.total / next.page_size))
        if (last < page) { setPage(last); return }
        setListing(next)
        setLoadError('')
        if (next.images.some(image => image.status === 'pending' || image.status === 'indexing')) {
          timer = window.setTimeout(() => void load(), 3000)
        }
      } catch (err) {
        if (!controller.signal.aborted) setLoadError(getApiErrorMessage(err, '加载图片失败'))
      }
    }
    void load()
    return () => { controller.abort(); window.clearTimeout(timer) }
  }, [workspaceId, datasetId, view, page, revision])

  async function run(operation: (signal: AbortSignal) => Promise<void>) {
    if (action.current) return
    const controller = new AbortController()
    action.current = controller
    setError('')
    setBusy(true)
    try {
      await operation(controller.signal)
      if (!controller.signal.aborted) refresh()
    } catch (err) {
      if (!controller.signal.aborted) setError(getApiErrorMessage(err, '操作失败，请重试'))
    } finally {
      action.current = null
      if (!controller.signal.aborted) {
        setBusy(false)
        setConfirmation(null)
      }
    }
  }

  return <div className="page dataset-library">
    <Link to="/datasets" className="dataset-library-back"><ArrowLeft size={15} aria-hidden />知识库</Link>
    <header className="dataset-library-header" data-view={view}>
      <div className="dataset-library-identity">
        <div className="dataset-library-icon"><Images size={25} aria-hidden /></div>
        <div className="dataset-library-heading">
          <p className="dataset-library-type">图片知识库</p>
          <h1>{dataset.name}</h1>
          {dataset.description && <p className="dataset-library-description">{dataset.description}</p>}
          {dataset.model && <div className="dataset-library-model">
            <Cpu size={14} aria-hidden />
            <span>索引模型</span>
            <strong>{dataset.model}</strong>
          </div>}
        </div>
      </div>
      <div className="dataset-library-header-actions">
        {view === 'gallery' && <button type="button" className="btn btn-primary" disabled={busy}
          onClick={openUpload}>
          <ImagePlus size={17} aria-hidden />添加图片
        </button>}
        <GalleryActions label="知识库的更多操作" disabled={busy}>
          <button type="button" className="dataset-gallery-action-danger" onClick={() => setConfirmation({ kind: 'dataset' })}>
            <Trash2 size={15} aria-hidden />删除知识库
          </button>
        </GalleryActions>
      </div>
    </header>
    <nav className="dataset-library-nav" aria-label="图片知识库导航">
      <Link to={galleryPath} aria-current={view === 'gallery' ? 'page' : undefined}>
        <Images size={16} aria-hidden />图片管理
      </Link>
      <Link to={searchPath} aria-current={view === 'search' ? 'page' : undefined}>
        <Search size={16} aria-hidden />命中测试
      </Link>
    </nav>

    {error && <div className="dataset-library-error dataset-image-error" role="alert"><CircleAlert size={17} aria-hidden />{error}</div>}

    {view === 'search' ? <ImageHitTest scope={scope} openPreview={setPreview} /> : (
      <section className="dataset-gallery-panel" aria-labelledby="dataset-gallery-title">
        <div className="dataset-gallery-toolbar">
          <div><h2 id="dataset-gallery-title">库内图片</h2>{listing && <span>{listing.total} 张</span>}</div>
          {listing && listing.total > 0 && <div className="dataset-gallery-layout" role="group" aria-label="图片布局">
            <button type="button" aria-label="网格视图" title="网格视图" aria-pressed={layout === 'grid'} onClick={() => setLayout('grid')}>
              <Grid2X2 size={17} aria-hidden />
            </button>
            <button type="button" aria-label="列表视图" title="列表视图" aria-pressed={layout === 'list'} onClick={() => setLayout('list')}>
              <List size={18} aria-hidden />
            </button>
          </div>}
        </div>
        {loadError && <div className="dataset-gallery-note" role="alert">
          <CircleAlert size={18} aria-hidden /><span>{loadError}</span>
          <button type="button" className="btn btn-secondary" onClick={refresh}>重试</button>
        </div>}
        {!listing && !loadError && <div className="dataset-gallery-state" role="status">
          <LoaderCircle className="dataset-library-spinner" size={23} aria-hidden />正在加载图片…
        </div>}
        {listing?.images.length === 0 && !loadError && <div className="dataset-gallery-empty">
          <span className="dataset-gallery-empty-icon"><UploadCloud size={28} aria-hidden /></span>
          <h3>添加第一批图片</h3>
          <p>选图后可编辑待上传图片，确认后再上传。</p>
          <button type="button" className="btn btn-secondary" disabled={busy} onClick={openUpload}>
            <ImagePlus size={16} aria-hidden />选择图片
          </button>
        </div>}
        {!!listing?.images.length && <div className="dataset-image-grid dataset-gallery-items" data-layout={layout}>
          {listing.images.map(picture => <GalleryItem key={picture.id} picture={picture} scope={scope} busy={busy}
            openPreview={() => setPreview(picture)}
            toggle={() => void run(async signal => { await datasetImages.setEnabled(workspaceId, datasetId, picture.id, !picture.enabled, signal) })}
            retry={() => void run(async signal => { await datasetImages.retry(workspaceId, datasetId, picture.id, signal) })}
            remove={() => setConfirmation({ kind: 'image', image: picture })} />)}
        </div>}
        {listing && listing.total > listing.page_size && <nav className="dataset-gallery-pagination" aria-label="图片分页">
          <Pagination variant="inline" currentPage={page} totalPages={Math.ceil(listing.total / listing.page_size)}
            onPageChange={next => { setListing(null); setPage(next) }} />
        </nav>}
      </section>
    )}
    {preview && <GalleryPreview key={preview.id} scope={scope} picture={preview} close={() => setPreview(null)} />}
    <ConfirmDialog open={!!confirmation} title={confirmation?.kind === 'dataset' ? '删除图片知识库' : '删除图片'}
      description={confirmation?.kind === 'dataset' ? `将删除「${dataset.name}」及其图片索引，引用该库的工作流将无法检索。`
        : confirmation?.kind === 'image' ? `删除「${confirmation.image.name}」后，该图片将从知识库和检索结果中移除。` : undefined}
      variant="danger" confirmText="删除" loading={busy} onCancel={() => setConfirmation(null)} onConfirm={() => {
        if (!confirmation) return
        void run(async signal => {
          if (confirmation.kind === 'dataset') {
            await datasetImages.removeDataset(workspaceId, datasetId, signal)
            if (!signal.aborted) navigate('/datasets', { replace: true })
          } else {
            await datasetImages.remove(workspaceId, datasetId, confirmation.image.id, signal)
          }
        })
      }} />
  </div>
}
