import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { api } from '@/api/client'
import { harnessApi, type HarnessDraft } from '@/api/harness'
import ApiResponseMode from '@/components/ApiResponseMode'

test('Harness 响应方式提供过程输出开关、广场和 API 可见性提示，工作流无此开关', () => {
  for (const checked of [false, true]) {
    const html = renderToStaticMarkup(<ApiResponseMode settings={{ async: true }} disabled
      steps={{ checked, onChange: () => assert.fail() }} onChange={() => assert.fail()} />)
    assert.match(html, /aria-label="响应方式"/)
    assert.match(html, /输出过程节点内容/)
    assert.match(html, /广场.*API.*步骤正文.*思考内容/s)
    assert.match(html, /关闭.*最终结果/)
    assert.match(html, /type="checkbox".*disabled/)
    assert.equal(html.includes('checked=""'), checked)
  }
  const workflow = renderToStaticMarkup(<ApiResponseMode settings={{ stream: true }} onChange={() => assert.fail()} />)
  assert.doesNotMatch(workflow, /输出过程节点内容|checkbox|广场/)
})

test('保存旧 Harness 草稿显式关闭过程输出，切换响应方式不改变独立的开关', async t => {
  const draft: HarnessDraft = {
    revision: 3, root_role: { id: 'root', name: '主智能体', model_id: '', provider_id: '', required: true, prompt: '' },
    roles: [], delegations: [], layout: {}, limits: { max_children: 4, max_depth: 3, max_steps: 20 }, failure_policy: 'required',
  }
  const puts = t.mock.method(api, 'put', async () => ({}))
  const client = harnessApi('10', '20')
  await client.save(draft)
  for (const include_steps of [true, false]) {
    for (const flags of [{ stream: true }, { async: true }, { stream: false, async: false }]) {
      await client.save({ ...draft, ...flags, include_steps })
    }
  }
  assert.deepEqual(puts.mock.calls.map(call => (call.arguments[1] as HarnessDraft).include_steps),
    [false, true, true, true, false, false, false])
  assert.ok(!('include_steps' in draft))
})
