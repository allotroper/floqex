export interface Crop {
  x: number
  y: number
  width: number
  height: number
}

export interface Point {
  x: number
  y: number
}

export const fullCrop: Crop = { x: 0, y: 0, width: 1, height: 1 }
export const maxImagePixels = 20_000_000

export type CropDragMode = 'move' | 'n' | 'ne' | 'e' | 'se' | 's' | 'sw' | 'w' | 'nw'

const defaultCropMinimum: Point = { x: 0.01, y: 0.01 }

function clamp(value: number, lower: number, upper: number) {
  return Math.min(upper, Math.max(lower, value))
}

function dragAxis(start: number, length: number, delta: number, mode: 'move' | 'start' | 'end' | 'fixed', minimum: number) {
  if (!Number.isFinite(delta) || delta === 0 || mode === 'fixed') return { start, length }
  if (mode === 'move') return { start: clamp(start + delta, 0, 1 - length), length }
  const end = Math.min(1, start + length)
  const least = Number.isFinite(minimum) ? clamp(minimum, 0, 1) : 0.01
  if (mode === 'start') {
    const next = clamp(start + delta, 0, Math.max(0, end - least))
    return next === start ? { start, length } : { start: next, length: end - next }
  }
  const next = clamp(end + delta, Math.min(1, start + least), 1)
  return next === end ? { start, length } : { start, length: next - start }
}

export function dragCrop(crop: Crop, delta: Point, mode: CropDragMode, minimum = defaultCropMinimum): Crop {
  const horizontal = mode === 'move' ? mode : mode.includes('w') ? 'start' : mode.includes('e') ? 'end' : 'fixed'
  const vertical = mode === 'move' ? mode : mode.includes('n') ? 'start' : mode.includes('s') ? 'end' : 'fixed'
  const x = dragAxis(crop.x, crop.width, delta.x, horizontal, minimum.x)
  const y = dragAxis(crop.y, crop.height, delta.y, vertical, minimum.y)
  if (x.start === crop.x && x.length === crop.width && y.start === crop.y && y.length === crop.height) return crop
  return { x: x.start, y: y.start, width: x.length, height: y.length }
}

export function rotateCrop(crop: Crop, clockwise: boolean): Crop {
  const { x, y, width, height } = crop
  return clockwise
    ? { x: Math.max(0, 1 - y - height), y: x, width: height, height: width }
    : { x: y, y: Math.max(0, 1 - x - width), width: height, height: width }
}

export function cropPixels(crop: Crop, width: number, height: number): Crop {
  const x = Math.min(width - 1, Math.round(crop.x * width))
  const y = Math.min(height - 1, Math.round(crop.y * height))
  return {
    x,
    y,
    width: Math.max(1, Math.min(width, Math.round((crop.x + crop.width) * width)) - x),
    height: Math.max(1, Math.min(height, Math.round((crop.y + crop.height) * height)) - y),
  }
}
