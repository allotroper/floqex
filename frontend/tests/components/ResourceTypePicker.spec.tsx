import assert from 'node:assert/strict'
import test from 'node:test'
import { FileText, Images } from 'lucide-react'
import { renderToStaticMarkup } from 'react-dom/server'
import ResourceTypePicker from '@/components/ResourceTypePicker'

test('类型卡片使用同组单选框，显示当前选项，提交期间禁用选择', () => {
  const options = [
    { value: 'document', title: '文档知识库', description: '检索文档', Icon: FileText },
    { value: 'image', title: '图片知识库', description: '检索图片', Icon: Images, tone: 'teal' },
  ] as const
  const markup = renderToStaticMarkup(<ResourceTypePicker label="知识库类型" options={options}
    value="document" onChange={() => assert.fail('render changed the type')} disabled />)
  assert.match(markup, /role="radiogroup" aria-label="知识库类型"/)
  assert.equal(markup.match(/resource-type-card--selected/g)?.length, 1)
  const radios = markup.match(/<input [^>]+>/g) ?? []
  assert.equal(radios.length, 2)
  for (const radio of radios) {
    assert.match(radio, /type="radio"/)
    assert.match(radio, /disabled=""/)
  }
  assert.match(radios[0], /value="document"/)
  assert.match(radios[0], /checked=""/)
  assert.match(radios[1], /value="image"/)
  assert.doesNotMatch(radios[1], /checked=""/)
  const name = (radio: string) => radio.match(/name="([^"]+)"/)?.[1]
  assert.ok(name(radios[0]))
  assert.equal(name(radios[0]), name(radios[1]))
})
