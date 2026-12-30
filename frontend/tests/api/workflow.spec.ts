import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import type { AxiosRequestConfig } from 'axios'
import { api } from '@/api/client'
import {
  consumeWorkflowStream, migrateLegacyStartNodeFields, missingAttachmentInput, sameReturnFields, typedReturnFields, workflowApi, workflowDebugInputs,
  hasImageQueryInput, imageQuerySourceOptions, sameAttachmentNodes, workflowAttachmentCapabilities,
  workflowAttachmentError, type WorkflowGraph, type WorkflowNode,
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

test('编辑器自行显示草稿保存结果时不重复弹出全局提示，失败仍返回调用方', async t => {
  const requests: AxiosRequestConfig[] = []
  const draft = graph()
  t.mock.method(api, 'post', async (url: string, body: unknown, config: AxiosRequestConfig) => {
    assert.equal(url, '/v1/workspace/12/apps/34/workflows/draws')
    assert.deepEqual(body, { graph: draft })
    requests.push(config)
    throw new Error('保存被拒绝')
  })
  await assert.rejects(workflowApi.saveDraws('12', '34', draft, true), /保存被拒绝/)
  await assert.rejects(workflowApi.saveDraws('12', '34', draft), /保存被拒绝/)
  assert.ok(requests[0].skipSuccessToast && requests[0].skipErrorToast)
  assert.ok(!requests[1].skipSuccessToast && !requests[1].skipErrorToast)
})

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

test('旧工作流的双附件权限迁移到同一个读取节点，保留控制图和同名业务参数', async () => {
  const { attachmentReaderChoices, migrateWorkflowAttachments, workflowAttachmentCapabilities, workflowAttachmentError } = await import('@/api/workflow')
  const old = graph()
  old.nodes[0].inputs!.data.push({ name: 'attachments', type: 'string', value: '业务附件编号' })
  const model = { ...old.nodes[1], id: 'reply', slug: 'llm', name: '回复',
    vision: { Enable: true, Source: 'turn.attachments', Configs: { Resolution: 'high' } }, receive_documents: true }
  const explicitlyOff = { ...model, id: 'other', vision: undefined, receive_files: false }
  const taken = { ...explicitlyOff, id: 'a77ac001-0000-4000-8000-000000000001', slug: 'code' }
  old.nodes = [old.nodes[0], model, explicitlyOff, taken]
  old.edges = [{ from_node_id: old.nodes[0].id, to_node_id: model.id }]
  const upgraded = migrateWorkflowAttachments(old)
  const [start, llm, other, existing, reader] = upgraded.nodes
  assert.equal(upgraded.nodes.length, 5)
  assert.equal(start.attachment_input, undefined)
  assert.deepEqual(start.inputs?.data.find(input => input.name === 'attachments_2'), { name: 'attachments_2', type: 'array[file]' })
  assert.equal(start.inputs?.data.find(input => input.name === 'attachments')?.value, '业务附件编号')
  assert.equal(upgraded.edges, old.edges)
  assert.equal(llm.id, model.id)
  assert.equal(other.file_source, undefined)
  assert.equal(other.receive_files, undefined)
  assert.equal(existing.id, taken.id)
  assert.notEqual(reader.id, taken.id)
  assert.match(reader.id, /^[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/)
  assert.deepEqual(llm.vision, { Configs: { Resolution: 'high' } })
  assert.equal(llm.receive_documents, undefined)
  assert.equal(reader.name, '文件读取')
  assert.equal(reader.operation, 'attachments')
  assert.deepEqual(reader.attachment_source, { node_id: start.id, field: 'attachments_2' })
  assert.match(String(llm.user_prompt), new RegExp(reader.id + '\\.images'))
  assert.match(String(llm.user_prompt), new RegExp(reader.id + '\\.files'))
  assert.equal(llm.image_source, undefined)
  assert.equal(llm.file_source, undefined)
  assert.deepEqual(attachmentReaderChoices(upgraded, llm.id, 'images'), [])
  assert.match(workflowAttachmentError(upgraded), /流程连线/)
  const connected = { ...upgraded, edges: [...upgraded.edges, { from_node_id: start.id, to_node_id: reader.id }] }
  assert.deepEqual(attachmentReaderChoices(connected, llm.id, 'images').map(node => node.id), [reader.id])
  assert.deepEqual(attachmentReaderChoices(connected, llm.id, 'files').map(node => node.id), [reader.id])
  assert.deepEqual(workflowAttachmentCapabilities(connected), { images: true, files: true })
  assert.equal(workflowAttachmentError(connected), '')
  assert.equal(migrateWorkflowAttachments(upgraded), upgraded)
  assert.equal(model.receive_documents, true)

  const { updateWorkflowNode, workflowDebugInputs } = await import('@/api/workflow')
  const inputs = { data: start.inputs!.data.map(input => input.name === 'attachments_2' ? { ...input, name: 'source_file', type: 'file' } : input) }
  const renamed = updateWorkflowNode(connected, start.id, { inputs }, 'attachments_2', 'source_file')
  assert.deepEqual(renamed.nodes.at(-1)?.attachment_source, { node_id: start.id, field: 'source_file' })
  assert.equal(renamed.edges, connected.edges)
  assert.deepEqual(workflowAttachmentCapabilities(renamed, 'source_file'), { images: true, files: true })
  assert.deepEqual(workflowAttachmentCapabilities(renamed, 'attachments'), { images: false, files: false })
  for (const key of ['user_prompt', 'system_prompt']) {
    const direct = updateWorkflowNode(renamed, llm.id, { [key]: '{{' + start.id + '.source_file}}' })
    assert.match(workflowAttachmentError(direct), /文件读取节点.*source_file/)
  }
  assert.equal(workflowAttachmentError(updateWorkflowNode(renamed, llm.id, { user_prompt: '{{' + start.id + '.attachments}}' })), '')
  assert.deepEqual(workflowDebugInputs(renamed, { text: 'test', source_file: 'stale ref', attachments: '编号' }),
    { data: [{ name: 'text', type: 'string', value: 'test' }, { name: 'attachments', type: 'string', value: '编号' }] })

  const ordinary = { data: inputs.data.map(input => input.name === 'source_file' ? { name: 'source_file', type: 'string' } : input) }
  const unbound = updateWorkflowNode(renamed, start.id, { inputs: ordinary }, 'source_file')
  assert.equal(unbound.nodes.at(-1)?.attachment_source, undefined)
  assert.match(workflowAttachmentError(unbound), /附件来源无效/)
})

test('工作流中断时能区分是否已收到会话标识', async () => {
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

test('工作流只用明确的输出上限错误码替换通用失败提示', async () => {
  const errorCode = 'model_output_limit_reached'
  const outputLimitMessage = '模型输出达到上限，请提高最大输出长度或缩小任务范围。'
  const providerDetail = 'generation interrupted or output limit reached'
  for (const { nodeCode, finalCode, message, nodeError } of [
    { nodeCode: errorCode, finalCode: errorCode, message: outputLimitMessage, nodeError: outputLimitMessage },
    { nodeCode: errorCode, finalCode: 'other_error', message: '运行失败，请重试', nodeError: outputLimitMessage },
    { nodeCode: undefined, finalCode: undefined, message: '运行失败，请重试', nodeError: providerDetail },
  ]) {
    const events = [
      { event: 'node_finished', data: { node_id: 'model', node_type: 'llm', status: 'failed', error: providerDetail, error_code: nodeCode } },
      { event: 'workflow_finished', data: { status: 'failed', error: providerDetail, error_code: finalCode } },
    ]
    const body = events.map(event => 'data: ' + JSON.stringify(event) + '\n\n').join('')
    let nodeFailure: string | undefined
    const result = await consumeWorkflowStream(new Response(body), {
      onNodes(nodes) { nodeFailure = nodes[0]?.error }, onConversation() {}, onMessage() {},
    })
    assert.equal(result.status, 'failed')
    assert.equal(result.message, message)
    assert.equal(result.detail, finalCode === errorCode ? undefined : providerDetail)
    assert.equal(nodeFailure, nodeError)
  }
})

test('附件来源拒绝下游、已删除或输出不匹配的读取节点，保存核对来源和开始入口', async () => {
  const { attachmentReaderChoices, createsWorkflowCycle, fileReadOperation, fileReaderIncludes, fileReaderMode,
    migrateWorkflowAttachments, sameAttachmentNodes, workflowAttachmentError } = await import('@/api/workflow')
  const fixture = graph()
  const start = fixture.nodes[0]
  const reader = { ...fixture.nodes[1], id: 'reader', name: '列表', slug: 'file_read', operation: 'list' as const }
  const model = { ...fixture.nodes[1], id: 'reply', name: '答复', slug: 'llm',
    file_source: { node_id: reader.id, field: 'files' as const } }
  const base = migrateWorkflowAttachments({ nodes: [start, reader, model], edges: [
    { from_node_id: start.id, to_node_id: reader.id }, { from_node_id: start.id, to_node_id: model.id },
  ] })
  const [begin, files, llm] = base.nodes
  assert.equal(workflowAttachmentError(base), '')
  assert.equal(fileReadOperation(undefined).value, 'list')
  assert.deepEqual(fileReadOperation('images').inputs, ['ordinal'])
  assert.deepEqual(fileReadOperation('parse').inputs, ['file_id', 'filename', 'ordinal', 'all', 'query', 'offset', 'limit'])
  assert.equal(createsWorkflowCycle(base, llm.id, files.id), true)
  assert.deepEqual(attachmentReaderChoices(base, llm.id, 'images'), [])
  assert.equal(fileReaderIncludes(files, 'images'), false)
  assert.equal(fileReaderIncludes(files, 'files'), true)
  assert.equal(fileReaderMode(files), 'list')
  const imageOnly = { ...files, include_images: true, include_files: false }
  assert.equal(fileReaderIncludes(imageOnly, 'images'), true)
  assert.equal(fileReaderIncludes(imageOnly, 'files'), false)
  const newlyAdded = { ...files, operation: 'list' as const, include_images: true, include_files: true }
  assert.equal(fileReaderIncludes(newlyAdded, 'images'), true)
  assert.equal(fileReaderIncludes(newlyAdded, 'files'), true)
  assert.equal(fileReaderIncludes(files, 'images'), false, 'old file-only nodes remain unchanged')
  assert.match(workflowAttachmentError({ ...base, nodes: [begin, { ...files, include_images: false, include_files: false }, llm] }), /无效的附件变量/)
  const bothWithSearch = { ...files, operation: 'search' as const, include_images: true, include_files: true }
  assert.equal(fileReaderIncludes(bothWithSearch, 'images'), true)
  assert.equal(fileReaderIncludes(bothWithSearch, 'files'), true)
  assert.equal(fileReaderMode(bothWithSearch), 'search')
  assert.deepEqual(attachmentReaderChoices({ ...base, nodes: [begin, imageOnly, llm] }, llm.id, 'images').map(n => n.id), [imageOnly.id])
  assert.deepEqual(attachmentReaderChoices({ ...base, nodes: [begin, imageOnly, llm] }, llm.id, 'files'), [])
  const blockedEdge = { ...base, edges: [...base.edges, { from_node_id: llm.id, to_node_id: files.id }] }
  const blockedInput = { ...base, nodes: [begin, { ...files, inputs: { data: [{ name: 'ordinal', type: 'int', value: '{{reply.count}}' }] } }, llm] }
  for (const graph of [blockedEdge, blockedInput, { ...base, nodes: [begin, llm] },
    { ...base, nodes: [begin, { ...files, operation: 'images' as const }, llm] }]) {
    assert.deepEqual(attachmentReaderChoices(graph, llm.id, 'files'), [])
    assert.match(workflowAttachmentError(graph), /无效的附件变量/)
  }
  assert.equal(sameAttachmentNodes(base, { ...base, nodes: [llm, begin, files] }), true)
  assert.equal(sameAttachmentNodes(base, { ...base, nodes: [{ ...begin, inputs: { data: begin.inputs!.data.filter(field => field.name !== 'attachments') } }, files, llm] }), false)
  assert.equal(sameAttachmentNodes(base, { ...base, nodes: [begin, { ...files, attachment_source: undefined }, llm] }), false)
  const removed = { ...base, nodes: [begin, files, { ...llm, user_prompt: '' }] }
  assert.equal(sameAttachmentNodes(base, removed), false)
  assert.equal(migrateWorkflowAttachments(removed), removed)
  assert.equal(sameAttachmentNodes(base, { ...base, nodes: [begin, files, { ...llm, file_source: model.file_source }] }), false)
  const second = { ...files, id: 'second' }
  const promptGraph = (user_prompt: string) => ({
    nodes: [begin, files, second, { ...llm, user_prompt }],
    edges: [...base.edges, { from_node_id: begin.id, to_node_id: second.id }],
  })
  assert.equal(workflowAttachmentError(promptGraph('{{reader.files}}{{reader.files}}{{reader.text}}{{second.text}}')), '')
  assert.match(workflowAttachmentError(promptGraph('{{reader.files}}{{second.files}}')), /各只能来自一个/)
  const legacyRequired = { ...base, nodes: [begin, { ...files, required: true }, llm] }
  assert.equal(sameAttachmentNodes(base, legacyRequired), true)
  const withoutRequired = migrateWorkflowAttachments(legacyRequired)
  assert.deepEqual(withoutRequired, base)
  assert.equal('required' in withoutRequired.nodes[1], false)
  assert.equal(workflowAttachmentError(withoutRequired), '')
})

test('附件绑定只用于数据依赖和环检测，不向画布添加控制连线', async () => {
  const { createsWorkflowCycle, migrateWorkflowAttachments, workflowAttachmentDependencies } = await import('@/api/workflow')
  const [start, llm] = graph().nodes
  const reader = { ...start, id: 'reader', slug: 'file_read', operation: 'attachments' as const }
  const consumer = { ...llm, slug: 'llm',
    image_source: { node_id: reader.id, field: 'images' as const },
    file_source: { node_id: reader.id, field: 'files' as const } }
  const bound = migrateWorkflowAttachments({ nodes: [start, reader, consumer], edges: [] })
  assert.deepEqual(workflowAttachmentDependencies(bound), [
    { from_node_id: start.id, to_node_id: reader.id },
    { from_node_id: reader.id, to_node_id: consumer.id },
  ])
  assert.equal(createsWorkflowCycle(bound, consumer.id, reader.id), true)
  assert.equal(createsWorkflowCycle(bound, start.id, reader.id), false)
  assert.deepEqual(bound.edges, [])
})


test('旧工作流只有一类附件权限时，新读取节点仍然只允许对应类型', async () => {
  const { migrateWorkflowAttachments, workflowAttachmentCapabilities } = await import('@/api/workflow')
  const [start, template] = graph().nodes
  const model = { ...template, id: 'reply', slug: 'llm', name: '答复' }
  const onlyImages = migrateWorkflowAttachments({ nodes: [start, {
    ...model, vision: { enable: true, source: 'turn.attachments' }, receive_files: false, receive_documents: true,
  }], edges: [] })
  assert.deepEqual(workflowAttachmentCapabilities(onlyImages), { images: false, files: false })
  assert.deepEqual(workflowAttachmentCapabilities({ ...onlyImages,
    edges: [{ from_node_id: start.id, to_node_id: onlyImages.nodes[2].id }] }), { images: true, files: false })
  assert.equal(onlyImages.nodes[2].operation, 'images')
  assert.equal(onlyImages.nodes[2].name, '文件读取')
  assert.equal(onlyImages.nodes[1].file_source, undefined)
  const onlyFiles = migrateWorkflowAttachments({ nodes: [start, { ...model, receive_documents: true, user_prompt: '保留 {{ordinary.files}}' },
    { ...template, id: 'ordinary', slug: 'constant' }], edges: [] })
  assert.deepEqual(workflowAttachmentCapabilities({ ...onlyFiles,
    edges: [{ from_node_id: start.id, to_node_id: onlyFiles.nodes[3].id }] }), { images: false, files: true })
  assert.equal(onlyFiles.nodes[1].user_prompt, '保留 {{ordinary.files}}\n{{' + onlyFiles.nodes[3].id + '.files}}')
  assert.equal(onlyFiles.nodes[3].operation, 'list')
  assert.equal(onlyFiles.nodes[3].name, '文件读取')
  assert.equal(onlyFiles.nodes[1].image_source, undefined)
})

test('仅合并可确认未改动的旧版自动生成双节点，保留手工节点、控制边及引用', async () => {
  const { migrateWorkflowAttachments } = await import('@/api/workflow')
  const [baseStart, template] = graph().nodes
  const start = { ...baseStart, attachment_input: true }
  const common = { slug: 'file_read', description: '', attachment_source: { node_id: start.id, field: 'attachments' as const } }
  const image = { ...common, id: 'a77ac001-0000-4000-8000-000000000001', name: '答复 · 读取图片', operation: 'images' as const,
    position: { x: 270, y: 330 }, inputs: { data: [{ name: 'ordinal', type: 'int', value: null }] } }
  const file = { ...common, id: 'a77ac001-0000-4000-8000-000000000002', name: '答复 · 列出文件', operation: 'list' as const,
    position: { x: 530, y: 330 }, outputs: { data: [{ name: 'files', type: 'array', value: null }] },
    inputs: { data: [{ name: 'before', type: 'string', value: null }] } }
  const model = { ...template, id: 'reply', slug: 'llm', name: '答复', position: { x: 390, y: 170 },
    image_source: { node_id: image.id, field: 'images' as const }, file_source: { node_id: file.id, field: 'files' as const } }
  const original = { nodes: [start, model, image, file], edges: [{ from_node_id: start.id, to_node_id: model.id }] }
  const merged = migrateWorkflowAttachments(original)
  const [, combinedModel, reader] = merged.nodes
  assert.equal(merged.nodes.length, 3)
  assert.equal(merged.edges, original.edges)
  assert.equal(reader.id, image.id)
  assert.equal(reader.position, image.position)
  assert.equal(reader.operation, 'attachments')
  assert.equal(reader.name, '文件读取')
  assert.equal(combinedModel.user_prompt, '{{' + image.id + '.images}}\n{{' + image.id + '.files}}')
  assert.deepEqual(merged.edges, [{ from_node_id: start.id, to_node_id: model.id }])
  assert.equal(migrateWorkflowAttachments(merged), merged)

  const switchImage = (next: WorkflowNode) => ({ ...original, nodes: [start, model, next, file] })
  const switchFile = (next: WorkflowNode) => ({ ...original, nodes: [start, model, image, next] })
  for (const modified of [
    switchImage({ ...image, inputs: { data: [{ name: 'ordinal', type: 'int', value: 1 }] } }),
    switchImage({ ...image, position: { x: 270, y: 310 } }),
    switchFile({ ...file, name: '我的文件节点' }),
    switchFile({ ...file, attachment_source: { ...file.attachment_source, node_id: 'another_start' } }),
    { ...original, edges: [...original.edges, { from_node_id: start.id, to_node_id: image.id }] },
    { ...original, nodes: [start, { ...model, user_prompt: '{{' + image.id + '.images}}' }, image, file] },
    { ...original, nodes: [...original.nodes, { ...model, id: 'other' }] },
    { ...original, nodes: [start, { ...model, image_source: { ...model.image_source, node_id: 'manually-created-reader' } },
      { ...image, id: 'manually-created-reader' }, file] },
  ]) {
    const migrated = migrateWorkflowAttachments(modified)
    assert.deepEqual(migrated.nodes.filter(node => node.slug === 'file_read'),
      modified.nodes.filter(node => node.slug === 'file_read'))
    assert.equal(migrated.edges, modified.edges)
    assert.equal(migrateWorkflowAttachments(migrated), migrated)
  }
})


test('直接解析文件可引用文本数组并接收上传，切换附件类型后校验返回字段', async () => {
  const { attachmentReaderChoices, fileExtractOutputs, migrateWorkflowAttachments, typedReturnFields,
    workflowAttachmentCapabilities, workflowAttachmentError } = await import('@/api/workflow')
  const [start, template] = graph().nodes
  const reader = { ...template, id: 'extractor', slug: 'file_read', operation: 'extract' as const }
  const llm = { ...template, id: 'reply', slug: 'llm', user_prompt: '{{extractor.text}}{{extractor.images}}' }
  const output = { ...template, id: 'out', slug: 'output_message', return_fields: [
    { name: 'body', type: 'array', source: 'node' as const, node_id: reader.id, field: 'text' },
  ] }
  const edges = [{ from_node_id: start.id, to_node_id: reader.id }]
  const draft = migrateWorkflowAttachments({ nodes: [start, reader, llm, output], edges })
  const [begin, extract] = draft.nodes
  assert.deepEqual(fileExtractOutputs(extract), [{ name: 'text', type: 'array' }, { name: 'images', type: 'array' }])
  assert.deepEqual(workflowAttachmentCapabilities(draft), { images: true, files: true })
  assert.equal(attachmentReaderChoices(draft, llm.id, 'text')[0].id, extract.id)
  assert.equal(attachmentReaderChoices(draft, llm.id, 'files').length, 0)
  assert.equal(workflowAttachmentError(draft), '')
  assert.deepEqual(typedReturnFields(draft).nodes[3].return_fields, output.return_fields)
  const imagesOnly = { ...draft, nodes: [begin, { ...extract, include_files: false }, llm, output] }
  assert.match(workflowAttachmentError(imagesOnly), /extractor.text/)
  assert.throws(() => typedReturnFields(imagesOnly), /来源无效/)
  assert.equal(draft.edges, edges)
})

test('附件来源要经显式上游连线，恢复连线后原绑定可用', async () => {
  const { hasAttachmentInput, workflowAttachmentError } = await import('@/api/workflow')
  const [seed, template] = graph().nodes
  const start = { ...seed, inputs: { data: [{ name: '合同', type: 'file' }] } }
  const reader = { ...template, slug: 'file_read', id: 'reader', operation: 'extract' as const, text_only_output: true,
    attachment_source: { node_id: start.id, field: '合同' } }
  const middle = { ...template, id: 'middle', slug: 'conversation' }
  const disconnected = { nodes: [start, middle, reader], edges: [] }
  assert.equal(hasAttachmentInput(disconnected, reader), false)
  assert.match(workflowAttachmentError(disconnected), /流程连线/)
  const edges = [{ from_node_id: start.id, to_node_id: middle.id }, { from_node_id: middle.id, to_node_id: reader.id }]
  const wired = { ...disconnected, edges }
  assert.equal(hasAttachmentInput(wired, reader), true)
  assert.equal(workflowAttachmentError(wired), '')
  assert.equal(hasAttachmentInput({ ...wired, nodes: [start, reader] }, reader), false)
})

test('附件来源列出所有已连通上游节点，只接受可授权的文件字段', async () => {
  const { attachmentSourceOptions, hasAttachmentInput, workflowAttachmentCapabilities, workflowAttachmentError } = await import('@/api/workflow')
  const [seed, template] = graph().nodes
  const start = { ...seed, inputs: { data: [{ name: 'uploads', type: 'array[file]' }] } }
  const legacy: WorkflowNode = { ...template, id: 'legacy', slug: 'file_read', operation: 'list',
    attachment_source: { node_id: start.id, field: 'uploads' } }
  const step: WorkflowNode = { ...template, id: 'step', slug: 'code', outputs: { data: [{ name: 'files', type: 'array[file]' }] } }
  const reader: WorkflowNode = { ...legacy, id: 'reader', operation: 'extract', text_only_output: true,
    attachment_source: { node_id: legacy.id, field: 'files' } }
  const e = (from_node_id: string, to_node_id: string) => ({ from_node_id, to_node_id })
  const g = { nodes: [start, legacy, step, reader], edges: [e(start.id, legacy.id), e(legacy.id, step.id), e(step.id, reader.id)] }
  assert.deepEqual(attachmentSourceOptions(g, reader.id).map(({ node, fields }) => [node.id, fields.map(field => field.name)]),
    [[start.id, ['uploads']], [legacy.id, ['files']], [step.id, []]])
  assert.deepEqual(attachmentSourceOptions({ ...g, edges: [] }, reader.id), [])
  assert.equal(hasAttachmentInput(g, reader), true)
  assert.equal(workflowAttachmentError(g), '')
  assert.deepEqual(workflowAttachmentCapabilities(g), { images: false, files: true })
  const forged = { ...reader, attachment_source: { node_id: step.id, field: 'files' } }
  assert.equal(hasAttachmentInput(g, forged), false)
  assert.match(workflowAttachmentError({ ...g, nodes: [start, legacy, step, forged] }), /来源无效/)
})

test('两项均未勾选的文件读取保留 text，可保存和引用且不声明上传能力', async () => {
  const { attachmentReaderChoices, fileExtractOutputs, isFileReaderDisabled, workflowAttachmentCapabilities,
    workflowAttachmentDependencies, workflowAttachmentError } = await import('@/api/workflow')
  const [start, template] = graph().nodes
  const reader: WorkflowNode = { ...template, id: 'reader', slug: 'file_read', operation: 'extract', text_only_output: true,
    include_images: false, include_files: false }
  const model: WorkflowNode = { ...template, id: 'model', slug: 'llm', user_prompt: '{{reader.text}}' }
  const g = { nodes: [start, reader, model], edges: [] }
  assert.equal(isFileReaderDisabled(reader), true)
  assert.deepEqual(fileExtractOutputs(reader), [{ name: 'text', type: 'array' }])
  assert.deepEqual(workflowAttachmentCapabilities(g), { images: false, files: false })
  assert.equal(workflowAttachmentError(g), '')
  assert.equal(attachmentReaderChoices(g, model.id, 'text')[0], reader)
  assert.deepEqual(workflowAttachmentDependencies(g), [{ from_node_id: reader.id, to_node_id: model.id }])
  assert.match(workflowAttachmentError({ ...g, nodes: [start, { ...reader, include_files: true }, model] }), /流程连线/)
})

test('新版文件读取接受图片用于 OCR，只公开 text，旧图片引用保持原契约', async () => {
  const { attachmentReaderChoices, fileExtractOutputs, migrateWorkflowAttachments,
    sameAttachmentNodes, workflowAttachmentCapabilities, workflowAttachmentError } = await import('@/api/workflow')
  const [seed, template] = graph().nodes
  const start = { ...seed, inputs: { data: [{ name: 'attachments', type: 'array[file]' }] } }
  const reader = { ...template, slug: 'file_read', id: 'reader', operation: 'extract' as const, include_files: false, include_images: true,
    attachment_source: { node_id: start.id, field: 'attachments' } }
  const edge = { from_node_id: start.id, to_node_id: reader.id }
  const untouched = migrateWorkflowAttachments({ nodes: [start, reader], edges: [edge] })
  assert.equal(untouched.nodes[1].text_only_output, true)
  const active = { ...template, id: 'reply', slug: 'llm', user_prompt: '{{reader.images}}' }
  const old = { nodes: [start, reader, active], edges: [edge] }
  assert.equal(migrateWorkflowAttachments(old), old)
  assert.equal(attachmentReaderChoices(old, active.id, 'images')[0].id, reader.id)
  assert.equal(workflowAttachmentError(old), '')
  const textOnly = untouched.nodes[1]
  assert.deepEqual(fileExtractOutputs(textOnly), [{ name: 'text', type: 'array' }])
  const model = { ...active, user_prompt: '{{reader.text}}' }
  const upgraded = { ...untouched, nodes: [start, textOnly, model] }
  assert.equal(attachmentReaderChoices(upgraded, model.id, 'text')[0].id, reader.id)
  assert.equal(workflowAttachmentError(upgraded), '')
  assert.deepEqual(attachmentReaderChoices(upgraded, model.id, 'images'), [])
  assert.deepEqual(workflowAttachmentCapabilities(upgraded), { images: true, files: false })
  assert.match(workflowAttachmentError({ ...old, nodes: [start, textOnly, active] }), /无效的附件变量/)
  assert.equal(sameAttachmentNodes(upgraded, { ...upgraded, nodes: [start, reader, model] }), false)
  const second = { ...textOnly, id: 'second' }
  assert.equal(workflowAttachmentError({
    nodes: [start, textOnly, second, { ...model, user_prompt: '{{reader.text}}{{second.text}}' }],
    edges: [edge, { from_node_id: start.id, to_node_id: second.id }],
  }), '')
})

test('仅引用 text 的旧版附件读取升级为合并文件和图片的 OCR 输出', async () => {
  const { fileExtractOutputs, migrateWorkflowAttachments, workflowAttachmentError } = await import('@/api/workflow')
  const [seed, template] = graph().nodes
  const start = { ...seed, inputs: { data: [{ name: 'attachments', type: 'array[file]' }] } }
  const reader: WorkflowNode = {
    ...template,
    id: 'reader',
    slug: 'file_read',
    operation: 'attachments',
    attachment_source: { node_id: start.id, field: 'attachments' },
    inputs: { data: [{ name: 'ordinal', type: 'int', value: null }] },
    outputs: { data: [
      { name: 'files', type: 'array' }, { name: 'images', type: 'array' }, { name: 'text', type: 'string' },
    ] },
  }
  const model: WorkflowNode = {
    ...template, id: 'model', slug: 'llm', user_prompt: '统计内容：{{reader.text}}',
  }
  const edge = { from_node_id: start.id, to_node_id: reader.id }
  const legacy = { nodes: [start, reader, model], edges: [edge] }
  const migrated = migrateWorkflowAttachments(legacy)
  const upgraded = migrated.nodes.find(node => node.id === reader.id)!
  assert.equal(upgraded.operation, 'extract')
  assert.equal(upgraded.text_only_output, true)
  assert.deepEqual(fileExtractOutputs(upgraded), [{ name: 'text', type: 'array' }])
  assert.equal(workflowAttachmentError(migrated), '')
  assert.equal(migrateWorkflowAttachments(migrated), migrated)

  for (const legacyPrompt of ['{{reader.files}}', '{{reader.images}}', '{{reader.text}}{{reader.files}}']) {
    const preserved = migrateWorkflowAttachments({
      ...legacy, nodes: [start, reader, { ...model, user_prompt: legacyPrompt }],
    })
    assert.equal(preserved.nodes.find(node => node.id === reader.id)?.operation, 'attachments')
  }
  const selectedImage = {
    ...reader, inputs: { data: [{ name: 'ordinal', type: 'int', value: 2 }] },
  }
  const selected = migrateWorkflowAttachments({ ...legacy, nodes: [start, selectedImage, model] })
  assert.equal(selected.nodes.find(node => node.id === reader.id)?.operation, 'attachments')
  const returnedFiles: WorkflowNode = {
    ...template, id: 'out', slug: 'output_message', return_fields: [
      { name: 'refs', type: 'array', source: 'node', node_id: reader.id, field: 'files' },
    ],
  }
  const withReturn = migrateWorkflowAttachments({ ...legacy, nodes: [start, reader, model, returnedFiles] })
  assert.equal(withReturn.nodes.find(node => node.id === reader.id)?.operation, 'attachments')
})


test('图片知识库只绑定已连接的开始节点单文件字段并保留保存后的来源', () => {
  const start: WorkflowNode = { id: 'start', slug: 'start', name: '开始', description: '', inputs: { data: [
    { name: 'photo', type: 'file' }, { name: 'files', type: 'array[file]' },
  ] } }
  const kb: WorkflowNode = { id: 'kb', slug: 'knowledge_base', name: '图片知识库', description: '',
    dataset_type: 'image', image_query_mode: 'image', image_query_source: { node_id: 'start', field: 'photo' } }
  const model: WorkflowNode = { id: 'model', slug: 'llm', name: '模型', description: '', user_prompt: '{{kb.images}}' }
  const draft: WorkflowGraph = { nodes: [start, kb, model], edges: [{ from_node_id: start.id, to_node_id: kb.id }] }
  assert.deepEqual(imageQuerySourceOptions(draft, kb.id).map(option => option.fields.map(field => field.name)), [['photo']])
  assert.ok(hasImageQueryInput(draft, kb))
  assert.deepEqual(workflowAttachmentCapabilities(draft, 'photo'), { images: true, files: false })
  assert.deepEqual(workflowAttachmentCapabilities(draft, 'files'), { images: false, files: false })
  assert.equal(workflowAttachmentError(draft), '')
  assert.match(workflowAttachmentError({ ...draft, edges: [] }), /单文件参数/)
  assert.ok(!sameAttachmentNodes(draft, { ...draft, nodes: [start, { ...kb, image_query_mode: 'text' }, model] }))
  assert.ok(!sameAttachmentNodes(draft, { ...draft, nodes: [start, kb, { ...model, user_prompt: '' }] }))
})
