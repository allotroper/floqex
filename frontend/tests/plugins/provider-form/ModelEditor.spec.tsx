import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { PROVIDER_PROTOCOLS } from '@/api/provider'
import ModelEditor, { modelInput, sameModel } from '@/plugins/provider-form/ModelEditor'

test('旧语言模型默认关闭视觉，单独开关必须保存，非语言模型不可开启', () => {
  const old = { model_name: 'model', model_type: 'llm' }
  const visual = { ...old, supports_vision: true }
  assert.ok(sameModel(old, { ...old, supports_vision: false }))
  assert.ok(!sameModel(old, visual))
  assert.ok(!sameModel({ ...old, supports_vision: false }, visual))
  assert.deepEqual(modelInput(visual), visual)
  assert.equal(modelInput(old).supports_vision, false)
  assert.equal(modelInput({ ...visual, model_type: 'reranker' }).supports_vision, false)
  const html = renderToStaticMarkup(<ModelEditor rows={[old, visual, { ...old, model_type: 'reranker' }]}
    protocol={PROVIDER_PROTOCOLS[0]} onChange={() => assert.fail()} />)
  assert.equal(html.match(/支持图片输入/g)?.length, 2)
  assert.equal(html.match(/checked=""/g)?.length, 1)
  assert.match(html, /只验证文本请求/)
})
