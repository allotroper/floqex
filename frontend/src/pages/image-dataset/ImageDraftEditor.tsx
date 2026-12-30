import { useEffect, useId, useLayoutEffect, useRef, useState, type PointerEvent } from 'react'
import { createPortal } from 'react-dom'
import { RotateCcw, RotateCw, Undo2, X } from 'lucide-react'
import { checkDatasetImage } from '@/api/datasetImages'
import { cropPixels, dragCrop, fullCrop, maxImagePixels, rotateCrop, type Crop, type CropDragMode, type Point } from './imageDraftCrop'
import './image-draft-editor.css'

interface Props {
  file: File
  onApply: (file: File) => void
  onClose: () => void
}

const cropHandles = ['nw', 'n', 'ne', 'e', 'se', 's', 'sw', 'w'] as const

interface CropGesture {
  pointer: number
  mode: CropDragMode
  from: Point
  frame: Point
  original: Crop
}

function rotatedSize(image: HTMLImageElement, turns: number) {
  const { naturalWidth: width, naturalHeight: height } = image
  return turns % 2 === 0 ? { width, height } : { width: height, height: width }
}

function drawImage(canvas: HTMLCanvasElement, image: HTMLImageElement, turns: number, crop: Crop, scale = 1) {
  const context = canvas.getContext('2d')
  if (!context) throw new Error('浏览器无法处理图片')
  const size = rotatedSize(image, turns)
  context.setTransform(scale, 0, 0, scale, 0, 0)
  context.translate(-crop.x, -crop.y)
  context.translate(size.width / 2, size.height / 2)
  context.rotate(turns * Math.PI / 2)
  context.drawImage(image, -image.naturalWidth / 2, -image.naturalHeight / 2)
}

const knownMimes: Record<string, string> = { jpg: 'image/jpeg', jpeg: 'image/jpeg', png: 'image/png', webp: 'image/webp' }
const extensions: Record<string, string> = { 'image/jpeg': 'jpg', 'image/png': 'png', 'image/webp': 'webp' }

function exportImage(image: HTMLImageElement, turns: number, crop: Crop, original: File) {
  const { width, height } = rotatedSize(image, turns)
  const area = cropPixels(crop, width, height)
  if (area.width * area.height > maxImagePixels) throw new Error('图片不得超过 2000 万像素')
  const canvas = document.createElement('canvas')
  canvas.width = area.width
  canvas.height = area.height
  drawImage(canvas, image, turns, area)
  const mime = knownMimes[original.name.split('.').at(-1)?.toLowerCase() ?? ''] ?? 'image/png'
  return new Promise<File>((resolve, reject) => {
    canvas.toBlob(blob => {
      canvas.width = canvas.height = 0
      const extension = blob && extensions[blob.type]
      if (!blob || !extension) {
        reject(new Error('无法保存编辑后的图片'))
        return
      }
      const stem = original.name.slice(0, original.name.lastIndexOf('.')) || '图片'
      const output = new File([blob], stem + '.' + extension, { type: blob.type })
      const invalid = checkDatasetImage(output)
      if (invalid) {
        reject(new Error('编辑后的图片须小于等于 5 MiB，请缩小裁剪范围后重试'))
        return
      }
      resolve(output)
    }, mime, 0.9)
  })
}

export default function ImageDraftEditor({ file, onApply, onClose }: Props) {
  const title = useId()
  const dialog = useRef<HTMLDialogElement>(null)
  const canvas = useRef<HTMLCanvasElement>(null)
  const picture = useRef<HTMLDivElement>(null)
  const active = useRef(false)
  const saving = useRef(false)
  const drag = useRef<CropGesture | null>(null)
  const [image, setImage] = useState<HTMLImageElement | null>(null)
  const [loadError, setLoadError] = useState('')
  const [saveError, setSaveError] = useState('')
  const [busy, setBusy] = useState(false)
  const [turns, setTurns] = useState(0)
  const [crop, setCrop] = useState(fullCrop)
  const [draftCrop, setDraftCrop] = useState<Crop | null>(null)

  useLayoutEffect(() => {
    const element = dialog.current
    const trigger = document.activeElement
    element?.showModal()
    active.current = true
    return () => {
      active.current = false
      element?.close()
      if (trigger instanceof HTMLElement && trigger.isConnected) trigger.focus()
    }
  }, [])

  useEffect(() => {
    setImage(null)
    setLoadError('')
    setSaveError('')
    setTurns(0)
    setCrop(fullCrop)
    setDraftCrop(null)
    const invalid = checkDatasetImage(file)
    if (invalid) {
      setLoadError(invalid)
      return
    }
    let current = true
    const url = URL.createObjectURL(file)
    const source = new Image()
    source.src = url
    void source.decode().then(() => {
      if (!current) return
      if (!source.naturalWidth || !source.naturalHeight) {
        setLoadError('图片无法读取')
      } else if (source.naturalWidth * source.naturalHeight > maxImagePixels) {
        setLoadError('图片不得超过 2000 万像素')
      } else {
        setImage(source)
      }
    }).catch(() => {
      if (current) setLoadError('无法读取图片，请换一张图片重试')
    }).finally(() => URL.revokeObjectURL(url))
    return () => {
      current = false
      URL.revokeObjectURL(url)
    }
  }, [file])

  const size = image ? rotatedSize(image, turns) : null
  useLayoutEffect(() => {
    if (!image || !canvas.current) return
    const { width, height } = rotatedSize(image, turns)
    const scale = Math.min(1, 960 / Math.max(width, height))
    canvas.current.width = Math.max(1, Math.ceil(width * scale))
    canvas.current.height = Math.max(1, Math.ceil(height * scale))
    try {
      drawImage(canvas.current, image, turns, { x: 0, y: 0, width, height }, scale)
    } catch {
      setLoadError('浏览器无法预览这张图片')
    }
  }, [image, turns])

  const visibleCrop = draftCrop ?? crop
  const pixelArea = size && cropPixels(visibleCrop, size.width, size.height)
  const unchanged = turns === 0 && crop.x === 0 && crop.y === 0 && crop.width === 1 && crop.height === 1
  const selectionStyle = {
    left: visibleCrop.x * 100 + '%', top: visibleCrop.y * 100 + '%',
    width: visibleCrop.width * 100 + '%', height: visibleCrop.height * 100 + '%',
  }

  function rotate(clockwise: boolean) {
    setSaveError('')
    setTurns(value => (value + (clockwise ? 1 : 3)) % 4)
    setCrop(value => rotateCrop(value, clockwise))
  }

  function reset() {
    setTurns(0)
    setCrop(fullCrop)
    setSaveError('')
  }

  function startCrop(event: PointerEvent<HTMLDivElement>) {
    if (event.button !== 0 || saving.current || drag.current || !(event.target instanceof Element)) return
    const target = event.target.closest<HTMLElement>('[data-crop-drag]')
    const action = target?.dataset.cropDrag
    const mode = action === 'move' ? action : cropHandles.find(handle => handle === action)
    if (!mode) return
    const { width, height } = event.currentTarget.getBoundingClientRect()
    if (!width || !height) return
    event.preventDefault()
    drag.current = {
      pointer: event.pointerId,
      mode,
      from: { x: event.clientX, y: event.clientY },
      frame: { x: width, y: height },
      original: crop,
    }
    event.currentTarget.setPointerCapture(event.pointerId)
    setDraftCrop(crop)
    setSaveError('')
  }

  function draggedSelection(gesture: CropGesture, event: PointerEvent<HTMLDivElement>) {
    return dragCrop(gesture.original, {
      x: (event.clientX - gesture.from.x) / gesture.frame.x,
      y: (event.clientY - gesture.from.y) / gesture.frame.y,
    }, gesture.mode)
  }

  function moveCrop(event: PointerEvent<HTMLDivElement>) {
    const gesture = drag.current
    if (gesture?.pointer === event.pointerId) setDraftCrop(draggedSelection(gesture, event))
  }

  function endCrop(event: PointerEvent<HTMLDivElement>) {
    const gesture = drag.current
    if (gesture?.pointer !== event.pointerId) return
    setCrop(draggedSelection(gesture, event))
    drag.current = null
    setDraftCrop(null)
  }

  function cancelCrop(pointer: number) {
    if (drag.current?.pointer !== pointer) return
    drag.current = null
    setDraftCrop(null)
    if (picture.current?.hasPointerCapture(pointer)) picture.current.releasePointerCapture(pointer)
  }

  function changeEdge(side: '左' | '上' | '右' | '下', value: number) {
    if (!Number.isFinite(value)) return
    const trim = Math.max(0, Math.min(99, value)) / 100
    const right = crop.x + crop.width
    const bottom = crop.y + crop.height
    switch (side) {
      case '左': {
        const x = Math.max(0, Math.min(trim, right - 0.01))
        setCrop({ ...crop, x, width: right - x })
        break
      }
      case '上': {
        const y = Math.max(0, Math.min(trim, bottom - 0.01))
        setCrop({ ...crop, y, height: bottom - y })
        break
      }
      case '右':
        setCrop({ ...crop, width: Math.max(0.01, 1 - trim - crop.x) })
        break
      case '下':
        setCrop({ ...crop, height: Math.max(0.01, 1 - trim - crop.y) })
        break
    }
    setSaveError('')
  }

  async function apply() {
    if (!image || loadError || saving.current || drag.current) return
    saving.current = true
    setBusy(true)
    setSaveError('')
    try {
      const edited = unchanged ? file : await exportImage(image, turns, crop, file)
      if (active.current) onApply(edited)
    } catch (error) {
      if (active.current) setSaveError(error instanceof Error ? error.message : '无法保存编辑后的图片')
    } finally {
      saving.current = false
      if (active.current) setBusy(false)
    }
  }

  return createPortal(
    <dialog ref={dialog} className="image-draft-editor" aria-labelledby={title}
      onCancel={event => {
        if (event.target !== event.currentTarget) return
        event.preventDefault()
        event.stopPropagation()
        if (!saving.current) onClose()
      }}
      onClick={event => {
        event.stopPropagation()
        if (event.target === event.currentTarget && !saving.current) onClose()
      }}
      onKeyDown={event => {
        event.stopPropagation()
        if (event.key === 'Escape' && drag.current) {
          event.preventDefault()
          cancelCrop(drag.current.pointer)
        }
      }}>
      <div className="image-draft-editor__shell">
        <header className="image-draft-editor__header">
          <h2 id={title}>编辑待上传图片</h2>
          <button type="button" className="icon-btn" aria-label="关闭编辑" onClick={onClose} disabled={busy}>
            <X size={19} aria-hidden />
          </button>
        </header>
        <div className="image-draft-editor__body">
          {loadError ? <p role="alert" className="error-msg">{loadError}</p> : !size ? (
            <p role="status" className="text-muted">正在读取图片…</p>
          ) : (
            <>
              <div className="image-draft-editor__stage">
                <div ref={picture} className="image-draft-editor__picture" data-dragging={draftCrop !== null}
                  style={{ aspectRatio: size.width + ' / ' + size.height, width: Math.min(640, 360 * size.width / size.height) }}
                  onPointerDown={startCrop} onPointerMove={moveCrop} onPointerUp={endCrop}
                  onPointerCancel={event => cancelCrop(event.pointerId)} onLostPointerCapture={event => cancelCrop(event.pointerId)}>
                  <canvas ref={canvas} role="img" aria-label="待上传图片裁剪预览" />
                  <div className="image-draft-editor__mask" aria-hidden>
                    <div style={selectionStyle} />
                  </div>
                  <div className="image-draft-editor__selection" style={selectionStyle} data-crop-drag="move" aria-hidden>
                    {cropHandles.map(handle => <span key={handle} className="image-draft-editor__handle"
                      data-handle={handle} data-crop-drag={handle} />)}
                  </div>
                </div>
              </div>
              <div className="image-draft-editor__tools">
                <div className="image-draft-editor__rotations">
                  <button type="button" className="btn btn-secondary" onClick={() => rotate(false)} disabled={busy || !!draftCrop}>
                    <RotateCcw size={16} aria-hidden />向左旋转
                  </button>
                  <button type="button" className="btn btn-secondary" onClick={() => rotate(true)} disabled={busy || !!draftCrop}>
                    <RotateCw size={16} aria-hidden />向右旋转
                  </button>
                  <button type="button" className="btn btn-secondary" onClick={reset} disabled={busy || !!draftCrop}>
                    <Undo2 size={16} aria-hidden />重置
                  </button>
                </div>
                {pixelArea && <span className="image-draft-editor__size">{pixelArea.width} × {pixelArea.height} 像素</span>}
              </div>
              <fieldset className="image-draft-editor__edges" disabled={busy || !!draftCrop}>
                <legend>裁剪边距（%）</legend>
                {([
                  ['左', crop.x], ['上', crop.y], ['右', 1 - crop.x - crop.width], ['下', 1 - crop.y - crop.height],
                ] as const).map(([side, value]) => (
                  <label key={side}>{side}
                    <input type="number" min={0} max={99} step={0.1} aria-label={'裁剪' + side + '边距（%）'}
                      value={Math.max(0, Math.round(value * 1000) / 10)}
                      onChange={event => changeEdge(side, event.target.value === '' ? 0 : event.target.valueAsNumber)} />
                  </label>
                ))}
              </fieldset>
              <p className="image-draft-editor__hint">拖动边角调整大小，拖动框内移动选区。也可直接输入裁剪边距。</p>
            </>
          )}
          {saveError && <p role="alert" className="error-msg">{saveError}</p>}
        </div>
        <footer className="image-draft-editor__actions">
          <button type="button" className="btn btn-secondary" onClick={onClose} disabled={busy}>取消</button>
          <button type="button" className="btn btn-primary" onClick={() => void apply()} disabled={busy || !!draftCrop || !size || !!loadError}>
            {busy ? '正在应用…' : '应用编辑'}
          </button>
        </footer>
      </div>
    </dialog>,
    document.body,
  )
}
