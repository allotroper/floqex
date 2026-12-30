import { useEffect, useRef, useState } from 'react'
import { ImageOff } from 'lucide-react'
import { datasetImages, type DatasetImage } from '@/api/datasetImages'

export type GalleryScope = { workspaceId: string; datasetId: string }

export default function GalleryPicture({ scope, picture, thumbnail }: {
  scope: GalleryScope
  picture: DatasetImage
  thumbnail: boolean
}) {
  const { workspaceId, datasetId } = scope
  const { id, name } = picture
  const frame = useRef<HTMLSpanElement>(null)
  const [src, setSrc] = useState('')
  const [failed, setFailed] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    let url = ''
    let observer: IntersectionObserver | undefined
    const load = () => {
      void datasetImages.content(workspaceId, datasetId, id, thumbnail, controller.signal)
        .then(({ data }) => {
          if (controller.signal.aborted) return
          if (!['image/jpeg', 'image/png', 'image/webp'].includes(data.type)) throw new Error('无效的图片响应')
          url = URL.createObjectURL(data)
          setSrc(url)
        }).catch(() => {
          if (!controller.signal.aborted) setFailed(true)
        })
    }

    if (thumbnail && frame.current && typeof IntersectionObserver !== 'undefined') {
      observer = new IntersectionObserver(([entry]) => {
        if (!entry.isIntersecting || controller.signal.aborted) return
        observer?.disconnect()
        load()
      }, { rootMargin: '180px' })
      observer.observe(frame.current)
    } else {
      load()
    }

    return () => {
      observer?.disconnect()
      controller.abort()
      if (url) URL.revokeObjectURL(url)
    }
  }, [workspaceId, datasetId, id, thumbnail])

  return <span ref={frame} className="dataset-picture-frame" data-state={failed ? 'failed' : src ? 'ready' : 'loading'}>
    {src ? <img src={src} alt={name} decoding="async" onError={() => { setSrc(''); setFailed(true) }} />
      : failed ? <span className="dataset-picture-placeholder"><ImageOff size={20} aria-hidden />无法预览</span>
        : <span className="dataset-picture-placeholder">加载图片…</span>}
  </span>
}
