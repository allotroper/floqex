import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { canTestProviderModel, PROVIDER_PROTOCOLS } from '@/api/provider'
import ModelEditor, { modelInput, sameModel } from '@/plugins/provider-form/ModelEditor'
import { supportsModelDrafts } from '@/plugins/provider-form/plateValidation'
import { getModelTypeLabel } from '@/utils/modelTypeLabels'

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

test('多模态向量模型保留维度并显示专用设置', () => {
  const dashscope = PROVIDER_PROTOCOLS.find(protocol => protocol.value === 'dashscope')
  assert.ok(dashscope)
  assert.equal(dashscope.label, 'DashScope')
  assert.deepEqual(dashscope.modelTypes, ['llm', 'text-embedding', 'reranker', 'multimodal-embedding', 'multimodal-reranker'])
  assert.equal(getModelTypeLabel('multimodal-embedding'), '多模态嵌入')
  assert.equal(getModelTypeLabel('multimodal-reranker'), '多模态重排')
  const saved = { model_name: 'qwen3-vl-embedding', model_type: 'multimodal-embedding', configs: { dimension: 1024 } }
  assert.equal(modelInput(saved).dimension, 1024)
  assert.equal(modelInput(saved).supports_vision, false)
  assert.ok(!sameModel(saved, { ...saved, dimension: 2560 }))
  const html = renderToStaticMarkup(<ModelEditor rows={[saved]} protocol={dashscope} onChange={() => assert.fail()} />)
  assert.match(html, /placeholder="供应商提供的模型 ID"/)
  assert.match(html, /value="qwen3-vl-embedding"/)
  assert.match(html, /向量维度/)
  assert.doesNotMatch(html, /请求路径|\/api\/v1\/services/)
  assert.match(html, /value="1024"/)
  assert.doesNotMatch(html, /支持图片输入/)
})


test('DashScope 可与 OpenAI 互切兼容模型，提示不支持的模型类型并按协议提供连接测试', () => {
  const dashscope = PROVIDER_PROTOCOLS.find(protocol => protocol.value === 'dashscope')!
  const openai = PROVIDER_PROTOCOLS[0]
  const llm = { model_name: 'existing', model_type: 'llm', supports_vision: true }
  const reranker = { model_name: 'ranker', model_type: 'reranker' }
  assert.ok(supportsModelDrafts(dashscope, [llm, reranker]))
  assert.ok(supportsModelDrafts(openai, [llm, reranker]))
  assert.ok(supportsModelDrafts(openai, [{ model_name: '', model_type: 'multimodal-embedding' }]))
  assert.ok(!supportsModelDrafts(openai, [{ model_name: '', model_type: 'multimodal-embedding', dimension: 1024 }]))
  assert.ok(!supportsModelDrafts(openai, [{ model_name: 'ranker-vl', model_type: 'multimodal-reranker' }]))
  for (const type of dashscope.modelTypes) assert.ok(canTestProviderModel('dashscope', type))
  assert.ok(!canTestProviderModel('dashscope', 'unknown'))
  assert.ok(canTestProviderModel('openai', 'llm'))
  assert.ok(!canTestProviderModel('openai', 'text-embedding'))
  assert.ok(!canTestProviderModel('openai', 'reranker'))
  const html = renderToStaticMarkup(<ModelEditor rows={[{ ...reranker, model_type: 'multimodal-reranker' }]}
    protocol={dashscope} onChange={() => assert.fail()} />)
  assert.match(html, /多模态重排/)
  assert.doesNotMatch(html, /请求路径|\/api\/v1\/services/)
  assert.doesNotMatch(html, /向量维度|支持图片输入/)
})
