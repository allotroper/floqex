import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import {
  consumeWorkflowStream, migrateLegacyStartNodeFields, missingAttachmentInput, sameReturnFields, typedReturnFields, workflowDebugInputs,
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

test('广场与调试在上传前检查必填业务参数，允许纯附件、零和 false', () => {
  const draft = graph()
  const fields = draft.nodes[0].inputs!.data
  fields.push({ name: 'customer', type: 'string', required: true, value: ' ' })
  fields[0].required = true
  fields.push({ name: 'conversation_id', type: 'string', required: true })
  assert.equal(missingAttachmentInput(fields), 'customer')
  for (const value of [false, 0, '0']) {
    fields[4].value = value
    assert.equal(missingAttachmentInput(fields), undefined)
  }
  const invalid = { text: '', customer: ' ' }
  assert.throws(() => workflowDebugInputs(draft, invalid, true), /customer/)
  delete draft.nodes[1].return_fields
  assert.throws(() => workflowDebugInputs(draft, invalid, true), /customer/)
  assert.deepEqual(workflowDebugInputs(draft, invalid), invalid)
  assert.deepEqual(workflowDebugInputs(draft, { text: '', customer: '0' }, true), { text: '', customer: '0' })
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

test('只有明确绑定本轮图片的 LLM 节点接收图片，保留旧版设置并校验保存结果', async () => {
  const { setTurnImages, receivesTurnImages, sameAttachmentNodes } = await import('@/api/workflow')
  const node = { ...graph().nodes[0], slug: 'llm', vision: { Enable: true, Configs: { Resolution: 'high' } } }
  assert.ok(!receivesTurnImages(node))
  const next = { ...node, ...setTurnImages(node, true) }
  assert.ok(receivesTurnImages(next))
  assert.deepEqual(next.vision, { enable: true, source: 'turn.attachments', Configs: node.vision.Configs })
  assert.ok(!receivesTurnImages({ ...next, ...setTurnImages(next, false) }))
  assert.ok(!receivesTurnImages({ ...next, slug: 'start' }))
  assert.ok(!sameAttachmentNodes({ nodes: [node], edges: [] }, { nodes: [next], edges: [] }))
})

test('文档接收开关独立保存，首轮中断能够区分是否已收到会话标识', async () => {
  const { sameAttachmentNodes } = await import('@/api/workflow')
  const node = { ...graph().nodes[0], slug: 'llm' }
  const before = { nodes: [{ ...node, receive_documents: true }], edges: [] }
  assert.equal(sameAttachmentNodes(before, { nodes: [node], edges: [] }), false)
  assert.equal(sameAttachmentNodes(before, before), true)
  const conversation = { event: 'node_finished', data: {
    node_type: 'start', node_id: 's', status: 'succeeded', outputs: { conversation_id: '74' } } }
  for (const include of [false, true]) {
    const body = include ? 'data: ' + JSON.stringify(conversation) + '\n\n' : ''
    let known = ''
    const result = await consumeWorkflowStream(new Response(body), {
      onConversation(id) { known = id }, onNodes() {}, onMessage() {},
    })
    assert.equal(result.interrupted, true)
    assert.equal(known, include ? '74' : '')
  }
})
