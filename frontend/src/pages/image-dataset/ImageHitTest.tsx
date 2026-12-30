import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { Image, Images, ImageUp, LoaderCircle, ScanSearch, Search, SlidersHorizontal, TextCursorInput, X } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { checkDatasetImage, datasetImages, imageAccept, maxImageSearchTopK, type DatasetImage, type DatasetImageHit } from '@/api/datasetImages'
import Checkbox from '@/components/Checkbox'
import GalleryPicture, { type GalleryScope } from './GalleryPicture'
import './image-hit-test.css'

type SearchMode = 'text' | 'image'
type SearchStatus = 'idle' | 'loading' | 'done' | 'error'
type Props = { scope: GalleryScope; openPreview: (picture: DatasetImage) => void }

const modes = [
  { value: 'text', label: '文本搜图', Icon: TextCursorInput },
  { value: 'image', label: '以图搜图', Icon: ScanSearch },
] as const

export default function ImageHitTest(props: Props) {
  return <HitTest key={JSON.stringify([props.scope.workspaceId, props.scope.datasetId])} {...props} />
}

function LocalImagePreview({ file }: { file: File }) {
  const [preview, setPreview] = useState('')
  useEffect(() => {
    const url = URL.createObjectURL(file)
    setPreview(url)
    return () => URL.revokeObjectURL(url)
  }, [file])
  return preview ? <img src={preview} alt="参考图片预览" /> : null
}

function HitTest({ scope, openPreview }: Props) {
  const id = useId()
  const [mode, setMode] = useState<SearchMode>('text')
  const [text, setText] = useState('')
  const [image, setImage] = useState<File | null>(null)
  const [fileError, setFileError] = useState('')
  const [dragging, setDragging] = useState(false)
  const [topK, setTopK] = useState(3)
  const [minimum, setMinimum] = useState(false)
  const [threshold, setThreshold] = useState(0.5)
  const [hits, setHits] = useState<DatasetImageHit[]>([])
  const [status, setStatus] = useState<SearchStatus>('idle')
  const [error, setError] = useState('')
  const input = useRef<HTMLInputElement>(null)
  const request = useRef<AbortController | null>(null)
  const dragDepth = useRef(0)
  useEffect(() => () => request.current?.abort(), [])

  const searching = status === 'loading'
  const validTopK = Number.isInteger(topK) && topK >= 1 && topK <= maxImageSearchTopK
  const validThreshold = !minimum || (threshold >= 0 && threshold <= 1)
  const canSearch = validTopK && validThreshold && (mode === 'text' ? !!text.trim() : !!image)

  function resetResults() {
    setStatus('idle')
    setError('')
    setHits([])
  }

  function chooseFile(files: FileList | null) {
    const file = files?.[0]
    if (!file) return
    const invalid = files.length > 1 ? '请选择一张参考图片' : checkDatasetImage(file)
    setFileError(invalid)
    setImage(invalid ? null : file)
    resetResults()
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault()
    if (!canSearch || request.current) return
    const controller = new AbortController()
    request.current = controller
    setStatus('loading')
    setError('')
    setHits([])
    try {
      const query = mode === 'image' && image ? { image } : { text: text.trim() }
      const { data } = await datasetImages.search(scope.workspaceId, scope.datasetId, query, topK, minimum ? threshold : undefined, controller.signal)
      if (controller.signal.aborted) return
      if (data.status !== 0 || !Array.isArray(data.data?.results)) throw new Error('检索结果格式无效')
      setHits([...data.data.results].sort((first, second) => second.score - first.score))
      setStatus('done')
    } catch (err) {
      if (!controller.signal.aborted) {
        setError(getApiErrorMessage(err, '图片检索失败，请重试'))
        setStatus('error')
      }
    } finally {
      if (request.current === controller) request.current = null
    }
  }

  return <div className="image-hit-test">
    <form className="image-hit-test__query" onSubmit={submit} aria-labelledby={`${id}-query`}>
      <header className="image-hit-test__heading">
        <h2 id={`${id}-query`}>检索查询</h2>
      </header>
      <div className="image-hit-test__modes" role="group" aria-label="检索方式">
        {modes.map(({ value, label, Icon }) => <button key={value} type="button" aria-pressed={mode === value}
          disabled={searching} onClick={() => {
            if (value !== mode) {
              setMode(value)
              setFileError('')
              resetResults()
            }
          }}>
          <Icon size={16} aria-hidden />{label}
        </button>)}
      </div>
      {mode === 'text' ? <div className="image-hit-test__field">
        <label htmlFor={`${id}-text`}>画面描述</label>
        <textarea id={`${id}-text`} rows={4} value={text} maxLength={4096} disabled={searching}
          placeholder="例如 靠窗的米色沙发，旁边有一盏落地灯" onChange={event => setText(event.target.value)} />
      </div> : <div className="image-hit-test__field">
        <label htmlFor={`${id}-file`}>参考图片</label>
        <input id={`${id}-file`} ref={input} type="file" accept={imageAccept} hidden disabled={searching} onChange={event => {
          chooseFile(event.currentTarget.files)
          event.currentTarget.value = ''
        }} />
        <div className="image-hit-test__drop" data-dragging={dragging} onDragEnter={event => {
          event.preventDefault()
          if (!searching && event.dataTransfer.types.includes('Files')) {
            dragDepth.current++
            setDragging(true)
          }
        }} onDragOver={event => {
          event.preventDefault()
          event.dataTransfer.dropEffect = searching ? 'none' : 'copy'
        }} onDragLeave={event => {
          event.preventDefault()
          dragDepth.current = Math.max(0, dragDepth.current - 1)
          if (dragDepth.current === 0) setDragging(false)
        }} onDrop={event => {
          event.preventDefault()
          dragDepth.current = 0
          setDragging(false)
          if (!searching) chooseFile(event.dataTransfer.files)
        }}>
          {image ? <>
            <LocalImagePreview key={`${image.name}-${image.lastModified}`} file={image} />
            <div className="image-hit-test__file-meta">
              <span title={image.name}>{image.name}</span>
              <button type="button" aria-label="替换参考图片" className="icon-btn" disabled={searching}
                onClick={() => input.current?.click()}><ImageUp size={16} aria-hidden /></button>
              <button type="button" aria-label="移除参考图片" className="icon-btn" disabled={searching} onClick={() => {
                setImage(null)
                resetResults()
              }}><X size={16} aria-hidden /></button>
            </div>
          </> : <button type="button" className="image-hit-test__upload" disabled={searching} onClick={() => input.current?.click()}>
            <ImageUp size={24} strokeWidth={1.65} aria-hidden />
            <strong>点击选择或拖入图片</strong>
            <span>JPEG、PNG、WebP，最大 5 MiB</span>
          </button>}
        </div>
        {fileError && <p className="image-hit-test__error" role="alert">{fileError}</p>}
      </div>}

      <fieldset className="image-hit-test__settings" disabled={searching}>
        <legend><SlidersHorizontal size={15} aria-hidden /> 检索设置</legend>
        <div className="image-hit-test__setting-row">
          <label htmlFor={`${id}-top-k`}>返回数量（Top K）</label>
          <input id={`${id}-top-k`} type="number" min={1} max={maxImageSearchTopK} step={1}
            value={Number.isNaN(topK) ? '' : topK} onChange={event => setTopK(event.target.valueAsNumber)} />
        </div>
        <div className="image-hit-test__setting-row">
          <Checkbox label="启用相似度阈值" checked={minimum} disabled={searching} onChange={setMinimum} />
          {minimum && <input aria-label="相似度阈值" type="number" min={0} max={1} step="any"
            value={Number.isNaN(threshold) ? '' : threshold} onChange={event => setThreshold(event.target.valueAsNumber)} />}
        </div>
      </fieldset>
      <button type="submit" className="btn btn-primary image-hit-test__submit" disabled={!canSearch || searching}>
        {searching ? <LoaderCircle className="image-hit-test__spinner" size={17} aria-hidden /> : <Search size={17} aria-hidden />}
        {searching ? '检索中…' : '开始检索'}
      </button>
    </form>

    <section className="image-hit-test__results" aria-labelledby={`${id}-results`} aria-busy={searching}>
      <header className="image-hit-test__heading">
        <h2 id={`${id}-results`}>检索结果</h2>
        {status === 'done' && <span className="image-hit-test__result-count" aria-live="polite">{hits.length} 张图片</span>}
      </header>
      {status === 'done' && hits.length > 0 ? <div className="dataset-image-grid image-hit-test__grid">
        {hits.map(({ image: picture, score }) => <article key={picture.id} className="dataset-image-card">
          <button type="button" className="dataset-image-thumb" aria-label={`预览 ${picture.name}`} onClick={() => openPreview(picture)}>
            <GalleryPicture scope={scope} picture={picture} thumbnail />
          </button>
          <div className="dataset-image-info image-hit-test__result-info">
            <strong title={picture.name}>{picture.name}</strong>
            <div className="image-hit-test__score"><span>相似度</span><strong>{(score * 100).toFixed(1)}%</strong></div>
          </div>
        </article>)}
      </div> : <div className="image-hit-test__empty" role={status === 'error' ? 'alert' : 'status'}>
        <div className="image-hit-test__empty-icon">
          {searching ? <LoaderCircle className="image-hit-test__spinner" size={26} aria-hidden /> :
            status === 'done' ? <Image size={26} strokeWidth={1.6} aria-hidden /> : <Images size={26} strokeWidth={1.6} aria-hidden />}
        </div>
        <strong>{searching ? '正在检索图片' : status === 'done' ? '未找到相似图片' : status === 'error' ? '检索失败' : '还没有检索结果'}</strong>
        {!searching && <p>{status === 'done' ? '试试调整画面描述、参考图片或相似度阈值。' :
          status === 'error' ? error : '输入画面描述或选择参考图片，然后开始检索。'}</p>}
      </div>}
    </section>
  </div>
}
