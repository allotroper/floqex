import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import {
  consumeWorkflowStream, migrateLegacyStartNodeFields, sameReturnFields, typedReturnFields, workflowDebugInputs,
  type WorkflowGraph,
} from '@/api/workflow'

function graph(): WorkflowGraph {
  return migrateLegacyStartNodeFields({
    nodes: [
      { id: '1', slug: 'start', name: '开始', description: '', outputs: { data: [
        { name: 'text', type: 'string' }, { name: 'guarantee', type: 'bool' },
        { name: 'amount', type: 'int' }, { name: 'items', type: 'array' },
      ] } },
      { id: '2', slug: 'output_message', name: '摘要', description: '',
        inputs: { data: [{ name: 'answer', type: 'string', value: '{{1.text}}' }] },
        return_fields: [
          { name: 'amount', type: 'int', source: 'constant', value: '0' },
          { name: 'rate', type: 'float', source: 'constant', value: '0.05' },
          { name: 'blank', type: 'string', source: 'constant', value: '' },
          { name: 'ok', type: 'bool', source: 'constant', value: false },
          { name: 'items', type: 'array', source: 'constant', value: '[0, false, null]' },
          { name: 'metadata', type: 'object', source: 'constant', value: '{"b":true,"a":"{{1.text}}"}' },
          { name: 'guarantee', type: 'bool', source: 'node', node_id: '1', field: 'guarantee' },
        ],
      },
    ],
    edges: [{ from_node_id: '1', to_node_id: '2' }],
  })
}

test('旧图转换与保存回读保留正文、六类返回值和布尔变量，拒绝字段丢失、冲突和错误类型', () => {
  const draft = graph()
  assert.deepEqual(draft.nodes[1].inputs?.data, [{ name: 'output', type: 'string', value: '{{1.text}}' }])
  const payload = typedReturnFields(draft)
  const saved = migrateLegacyStartNodeFields(JSON.parse(JSON.stringify(payload)))
  const fields = saved.nodes[1].return_fields!
  assert.deepEqual(fields.map(f => f.value), [0, 0.05, '', false, [0, false, null], { a: '{{1.text}}', b: true }, undefined])
  assert.deepEqual(fields[6], { name: 'guarantee', type: 'bool', source: 'node', node_id: '1', field: 'guarantee' })
  fields[5].value = { a: '{{1.text}}', b: true }
  assert.ok(sameReturnFields(payload, saved))
  assert.ok(sameReturnFields(payload, typedReturnFields(saved)))
  fields[3].value = true
  assert.ok(!sameReturnFields(payload, saved))
  fields[3].value = false
  fields.pop()
  assert.ok(!sameReturnFields(payload, saved))
  assert.ok(!sameReturnFields(payload, undefined))
  fields[0].value = 'false'
  assert.throws(() => typedReturnFields(saved), /amount/)
  fields[0].value = 0
  fields[0].name = 'ok'
  assert.throws(() => typedReturnFields(saved), /重复/)
  draft.nodes[0].inputs!.data[1].type = 'string'
  assert.throws(() => typedReturnFields(draft), /guarantee/)
})

test('结构化调试按声明传参，保留空文本、零和 false，忽略已移除的字段', () => {
  const raw = { text: '', guarantee: 'false', amount: '0', items: '[0,false,null]', stale: 'private' }
  assert.deepEqual(workflowDebugInputs(graph(), raw), { data: [
    { name: 'text', type: 'string', value: '' }, { name: 'guarantee', type: 'bool', value: false },
    { name: 'amount', type: 'int', value: 0 }, { name: 'items', type: 'array', value: [0, false, null] },
  ] })
  assert.throws(() => workflowDebugInputs(graph(), { ...raw, amount: '1.5' }), /amount/)
  assert.throws(() => workflowDebugInputs(graph(), { ...raw, items: '[1e900]' }), /安全范围/)
  const old = graph()
  delete old.nodes[1].return_fields
  assert.deepEqual(workflowDebugInputs(old, raw), raw)
})

test('仅调试成功的终态展示结构化返回值', async () => {
  for (const status of ['succeeded', 'failed', 'canceled']) {
    const fields = { accepted: false, amount: 0 }
    const event = { event: 'workflow_finished', data: { status, outputs: { fields } } }
    const response = new Response('data: ' + JSON.stringify(event) + '\n\n')
    let seen: unknown
    const result = await consumeWorkflowStream(response, {
      onFields: v => { seen = v },
      onMessage() {}, onConversation() {}, onNodes() {},
    })
    assert.equal(result.status, status)
    assert.deepEqual(seen, status === 'succeeded' ? fields : undefined)
  }
})
