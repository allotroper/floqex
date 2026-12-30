import assert from 'node:assert/strict'
import { test } from 'node:test'
import { cropPixels, dragCrop, fullCrop, rotateCrop, type CropDragMode } from '@/pages/image-dataset/imageDraftCrop'

test('四分之一旋转保留原选中的像素', () => {
  const crop = { x: 0.25, y: 0.125, width: 0.625, height: 0.5 }
  assert.deepEqual(cropPixels(crop, 800, 400), { x: 200, y: 50, width: 500, height: 200 })
  const clockwise = rotateCrop(crop, true)
  assert.deepEqual(cropPixels(clockwise, 400, 800), { x: 150, y: 200, width: 200, height: 500 })
  assert.deepEqual(rotateCrop(clockwise, false), crop)
  assert.deepEqual(rotateCrop(fullCrop, true), fullCrop)
})

test('贴边和极小的裁剪范围始终留在原图且不输出零像素', () => {
  assert.deepEqual(cropPixels({ x: 0.991, y: 0.991, width: 0.009, height: 0.009 }, 8, 5),
    { x: 7, y: 4, width: 1, height: 1 })
  assert.deepEqual(cropPixels(fullCrop, 8000, 1250), { x: 0, y: 0, width: 8000, height: 1250 })
})

test('移动保持裁剪尺寸并在原图边界停止', () => {
  const crop = { x: 0.25, y: 0.375, width: 0.5, height: 0.25 }
  assert.deepEqual(dragCrop(crop, { x: -3, y: 3 }, 'move'), { ...crop, x: 0, y: 0.75 })
  assert.deepEqual(dragCrop(crop, { x: 3, y: -3 }, 'move'), { ...crop, x: 0.5, y: 0 })
  assert.strictEqual(dragCrop(fullCrop, { x: 0.2, y: -0.3 }, 'move'), fullCrop)
})

test('所有手柄只移动对应边，角点缩放保留对角', () => {
  const crop = { x: 0.25, y: 0.25, width: 0.5, height: 0.5 }
  const cases: [CropDragMode, [number, number, number, number]][] = [
    ['n', [0.25, 0.375, 0.5, 0.375]],
    ['ne', [0.25, 0.375, 0.625, 0.375]],
    ['e', [0.25, 0.25, 0.625, 0.5]],
    ['se', [0.25, 0.25, 0.625, 0.625]],
    ['s', [0.25, 0.25, 0.5, 0.625]],
    ['sw', [0.375, 0.25, 0.375, 0.625]],
    ['w', [0.375, 0.25, 0.375, 0.5]],
    ['nw', [0.375, 0.375, 0.375, 0.375]],
  ]
  for (const [mode, [x, y, width, height]] of cases) {
    assert.deepEqual(dragCrop(crop, { x: 0.125, y: 0.125 }, mode), { x, y, width, height }, mode)
    assert.strictEqual(dragCrop(crop, { x: 0, y: 0 }, mode), crop, mode)
  }
})

test('缩放在图片边界和最小尺寸停止，不翻转裁剪框', () => {
  const crop = { x: 0.25, y: 0.375, width: 0.5, height: 0.5 }
  const minimum = { x: 0.125, y: 0.25 }
  assert.deepEqual(dragCrop(crop, { x: 2, y: 3 }, 'nw', minimum),
    { x: 0.625, y: 0.625, width: 0.125, height: 0.25 })
  assert.deepEqual(dragCrop(crop, { x: -2, y: -3 }, 'se', minimum),
    { x: 0.25, y: 0.375, width: 0.125, height: 0.25 })
  assert.deepEqual(dragCrop(crop, { x: -2, y: 2 }, 'sw', minimum),
    { x: 0, y: 0.375, width: 0.75, height: 0.625 })
  assert.strictEqual(dragCrop(fullCrop, { x: 0.2, y: 0.3 }, 'se'), fullCrop)
  assert.strictEqual(dragCrop({ ...crop }, { x: 0.1, y: 0 }, 'n').height, crop.height)
  assert.ok(Math.abs(dragCrop(fullCrop, { x: 2, y: 0 }, 'w').width - 0.01) < 1e-12)
})
