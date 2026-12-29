import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { Settings2 } from 'lucide-react'
import type { WorkflowGraph, WorkflowNode } from '@/api/workflow'
import { workflowAttachmentError } from '@/api/workflow'
import BoardCard from '@/pages/workflow/BoardCard'
import BoardEdges from '@/pages/workflow/BoardEdges'
import NodeNavigator from '@/pages/workflow/NodeNavigator'
import NodeSettingsSection from '@/pages/workflow/NodeSettingsSection'
import WorkflowBoardMenu, { nodeSubmenuPlacement, type WorkflowMenuTarget } from '@/pages/workflow/WorkflowBoardMenu'
import { attachmentReaderOutputs, fileReaderPromptNodes, legacyReaderInputs } from '@/pages/workflow/display'
import { initialView } from '@/pages/workflow/useWorkflowView'
import { NODE_W } from '@/pages/workflow/layout'

const start: WorkflowNode = {
  id: 's', slug: 'start', name: '开始', description: '', position: { x: -80, y: 60 },
  inputs: { data: [{ name: 'text', type: 'string' }, { name: '合同', type: 'file' }] },
}
const reader: WorkflowNode = {
  id: 'r', slug: 'file_read', name: '读取合同', description: '', position: { x: 480, y: 60 },
  operation: 'extract', attachment_source: { node_id: 's', field: '合同' },
}
const graph = { nodes: [start, reader], edges: [] }
const noop = () => {}
function card(node: WorkflowNode, draft: WorkflowGraph = graph) {
  return renderToStaticMarkup(<BoardCard graph={draft} node={node} selected={false} inputFailures={new Map()}
    nodeRef={noop} connecting={false} inspect={noop} locate={noop} onMenu={noop} onConnect={noop} />)
}

test('画布保留附件来源和输出，不把参数引用绘制成控制连线', () => {
  assert.match(card(start), /合同.*file/s)
  assert.doesNotMatch(card(start), /data-port-in/)
  assert.match(card(reader), /附件来源不可用/)
  const body = card(reader, { ...graph, edges: [{ from_node_id: 's', to_node_id: 'r' }] })
  assert.match(body, /开始 · 合同/)
  assert.match(body, /text.*Array\[String\]/s)
  assert.doesNotMatch(body, /Array\[Image\]/)
  const edges = renderToStaticMarkup(<BoardEdges graph={graph} heights={{}} traversed={new Map()} hasFailure={() => false} onRemove={noop} onMenu={noop} />)
  assert.doesNotMatch(edges, /<path/)
})

test('文件读取画布只显示 text，兼容参数仍可用于旧版下游引用', () => {
  const ordinal = { name: 'ordinal', type: 'int', value: '{{s.index}}' }
  const filename = { name: 'filename', type: 'string' }
  const legacy: WorkflowNode = {
    ...reader, operation: 'attachments', inputs: { data: [ordinal, filename] },
  }
  assert.deepEqual(legacyReaderInputs({ ...legacy, inputs: { data: [{ ...ordinal, value: ' ' }, filename] } }), [])
  assert.deepEqual(legacyReaderInputs(legacy), [ordinal])
  assert.deepEqual(legacyReaderInputs({ ...legacy, operation: 'parse' }), [ordinal, filename])
  assert.deepEqual(legacyReaderInputs({ ...legacy, operation: 'extract' }), [])
  assert.deepEqual(attachmentReaderOutputs(legacy).map(output => output.name), ['text', 'images', 'files'])
  const oldCard = card(legacy)
  assert.match(oldCard, /text.*Array\[String\]/s)
  assert.doesNotMatch(oldCard, /Array\[File\]|Array\[Image\]|ordinal/)
  assert.doesNotMatch(card({ ...reader, include_images: false }), /images|Array\[Image\]/)
  assert.doesNotMatch(card({ ...reader, include_files: false }), /Array\[String\]/)
  assert.match(card({ ...reader, include_files: false, text_only_output: true }), /text.*Array\[String\]/s)
})

test('用户提示词只能新增文件读取的 text 引用，旧引用仍有效', () => {
  const legacy: WorkflowNode = { ...reader, operation: 'attachments' }
  const legacyImages: WorkflowNode = { ...reader, id: 'legacyImages', operation: 'images' }
  const ocr: WorkflowNode = { ...reader, id: 'ocr', text_only_output: true, include_images: true, include_files: false }
  const model: WorkflowNode = { id: 'llm', slug: 'llm', name: 'LLM', description: '', user_prompt: '{{r.files}} {{r.images}}' }
  const draft = {
    nodes: [start, legacy, legacyImages, ocr, model],
    edges: [legacy, legacyImages, ocr].map(node => ({ from_node_id: start.id, to_node_id: node.id })),
  }
  const choices = fileReaderPromptNodes(draft, model.id)
  assert.deepEqual(choices.map(node => [node.id, node.outputs?.data]), [
    [legacy.id, [{ name: 'text', type: 'array' }]],
    [ocr.id, [{ name: 'text', type: 'array' }]],
  ])
  assert.equal(workflowAttachmentError(draft), '')
  assert.equal(workflowAttachmentError({
    ...draft, nodes: [...draft.nodes.slice(0, -1), { ...model, user_prompt: '{{r.text}}' }],
  }), '')
})

test('意图目标断开时保留原规则并在节点上说明，重连后提示消失', () => {
  const intent = { ...start, slug: 'intent_recognition', intent_matching: [{ intent: '核对条款', node_id: 'r' }] }
  assert.match(card(intent), /意图目标已断开/)
  assert.doesNotMatch(card(intent, { ...graph, edges: [{ from_node_id: 's', to_node_id: 'r' }] }), /意图目标已断开/)
  assert.equal(intent.intent_matching[0].node_id, 'r')
})

test('节点导航区分已添加节点和模板，禁止再新增开始节点', () => {
  const render = (library: boolean) => renderToStaticMarkup(<NodeNavigator library={library}
    nodes={graph.nodes} templates={[start, { ...reader, name: '文件读取' }]} selected="r" settings={null}
    onLibrary={noop} onClose={noop} onSelect={noop} onAdd={noop} onSettings={noop}
    onDrag={noop} progress={new Map()} failed={() => false} />)
  assert.match(render(false), /流程节点.*aria-pressed="true".*读取合同/s)
  assert.doesNotMatch(render(false), /快速添加/)
  assert.match(render(false), /<footer>.*应用设置.*API 设置.*<\/footer>/s)
  assert.match(render(true), /搜索节点类型.*draggable="true".*文件读取/s)
  assert.doesNotMatch(render(true), /开始|读取合同/)
})

test('空白画布右键先只显示添加入口，节点及连线菜单独立，固定节点不能删', () => {
  const anchor = { origin: {} as HTMLElement, x: 100, y: 300 }
  const canvas = { ...anchor, point: { x: -120, y: 50 } }
  const render = (target: WorkflowMenuTarget, templates = [start, { ...reader, name: '文件读取' }]) =>
    renderToStaticMarkup(<WorkflowBoardMenu target={target} templates={templates}
      add={noop} inspect={noop} center={noop} remove={noop} close={noop} />)
  const palette = render(canvas)
  assert.match(palette, /role="menu" aria-label="画布操作".*role="menuitem" aria-haspopup="menu" aria-expanded="false".*添加节点/s)
  assert.doesNotMatch(palette, /节点类型|文件读取|开始|删除节点|移除连线/)
  assert.equal(palette.match(/role="menuitem"/g)?.length, 1)
  const cardMenu = render({ ...anchor, node: reader })
  assert.match(cardMenu, /读取合同.*节点设置.*居中显示.*删除节点/s)
  assert.doesNotMatch(cardMenu, /添加节点|移除连线/)
  assert.doesNotMatch(render({ ...anchor, node: start }), /删除节点/)
  assert.doesNotMatch(render({ ...anchor, node: { ...start, slug: 'end' } }), /删除节点/)
  const edgeMenu = render({ ...anchor, edge: { from_node_id: start.id, to_node_id: reader.id } })
  assert.match(edgeMenu, /连线操作.*移除连线/s)
  assert.doesNotMatch(edgeMenu, /添加节点|删除节点/)
})

test('添加节点子菜单靠近边缘时向内展开，窄屏两侧空间不足时改为上下展开', () => {
  const parent = { x: 80, y: 100, width: 154, height: 50 }
  const desktop = { width: 700, height: 500 }
  const narrow = { width: 390, height: 330 }
  const toRight = nodeSubmenuPlacement(parent, desktop, 380)
  assert.equal(toRight.left, 153)
  assert.equal(toRight.top, 0)
  const toLeft = nodeSubmenuPlacement({ ...parent, x: 540, y: 442 }, desktop, 380)
  assert.equal(toLeft.left, -195)
  assert.equal(442 + toLeft.top + 380, 494)
  const below = nodeSubmenuPlacement({ ...parent, x: 117, y: 40 }, narrow, 380)
  assert.equal(below.top, 49)
  assert.equal(40 + below.top + below.maxHeight, 324)
  const above = nodeSubmenuPlacement({ ...parent, x: 117, y: 264 }, narrow, 380)
  assert.equal(264 + above.top, 6)
  assert.equal(above.width, 196)
})

test('节点编辑区展示折叠摘要，定位报错时展开对应分组', () => {
  const render = (issue?: { node: WorkflowNode; field: string; message: string }) =>
    renderToStaticMarkup(<NodeSettingsSection title="执行设置" icon={Settings2} summary="30 秒" issue={issue}
      add={{ label: '添加参数', run: noop }}>
      <input aria-label="超时（秒）" defaultValue={30} />
    </NodeSettingsSection>)
  const collapsed = render()
  assert.match(collapsed, /aria-expanded="false".*执行设置.*30 秒/s)
  assert.match(collapsed, /添加参数.*hidden=""/s)
  assert.doesNotMatch(collapsed, /超时（秒）/)
  const opened = render({ node: { ...reader, slug: 'code' }, field: 'timeout_seconds', message: '代码执行超时' })
  assert.match(opened, /aria-expanded="true".*执行设置.*超时（秒）/s)
  assert.doesNotMatch(opened, /hidden="".*超时（秒）/s)
})

test('常驻配置组直接显示可编辑字段，标题没有折叠操作', () => {
  const markup = renderToStaticMarkup(<NodeSettingsSection title="基本信息" icon={Settings2} alwaysOpen>
    <textarea aria-label="描述" defaultValue="工作流开始节点" />
  </NodeSettingsSection>)
  assert.match(markup, /<h3>.*基本信息.*<\/h3>.*<textarea.*工作流开始节点/s)
  assert.doesNotMatch(markup, /<button|aria-expanded|hidden=""/)
})

test('窄屏长流程首屏可阅读开始节点，桌面短流程保持原比例', () => {
  const view = initialView([reader, start], {}, { width: 360, height: 460 })
  assert.ok(view.zoom >= .75)
  const left = view.x + start.position!.x * view.zoom
  assert.ok(left > 0 && left + NODE_W * view.zoom < 360)
  assert.equal(initialView([start, reader], {}, { width: 1140, height: 700 }).zoom, 1)
})
