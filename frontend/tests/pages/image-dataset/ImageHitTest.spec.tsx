import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import ImageHitTest from '@/pages/image-dataset/ImageHitTest'

test('图片命中测试先显示文本查询，提交前保持检索按钮禁用', () => {
  const html = renderToStaticMarkup(<ImageHitTest scope={{ workspaceId: 'workspace', datasetId: 'gallery' }}
    openPreview={() => assert.fail('检索前不能预览结果')} />)
  assert.match(html, /aria-pressed="true"[^>]*>.*?文本搜图/)
  assert.match(html, /aria-pressed="false"[^>]*>.*?以图搜图/)
  assert.match(html, /<textarea [^>]+>/)
  assert.match(html, /<button type="submit"[^>]+disabled=""/)
  assert.match(html, /还没有检索结果/)
  assert.doesNotMatch(html, /type="file"|相似度阈值" type="number"/)
})
