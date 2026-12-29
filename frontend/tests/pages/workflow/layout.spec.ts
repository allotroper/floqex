import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { WorkflowGraph, WorkflowNode } from '@/api/workflow'
import { arrangeWorkflow, fitWorkflow, GRID_SIZE, MAX_ZOOM, MIN_ZOOM, NODE_H, NODE_W, workflowNodePosition } from '@/pages/workflow/layout'
import { boardPoint, zoomView } from '@/pages/workflow/useWorkflowView'
import { workflowEdgeRoutes } from '@/pages/workflow/edgeGeometry'

const node = (id: string, slug = 'code'): WorkflowNode => ({ id, slug, name: id, description: '' })
const edge = (from: string, to: string) => ({ from_node_id: from, to_node_id: to })

test('工作流整理按依赖排列分支和汇合，保留节点顺序及控制连线', () => {
  const reader = { ...node('file', 'file_read'), attachment_source: { node_id: 'start', field: 'uploads' } }
  const model = { ...node('model', 'llm'), user_prompt: '{{file.text}}' }
  const original: WorkflowGraph = {
    nodes: [node('join'), reader, model, node('start', 'start'), node('validation'), node('standalone')],
    edges: [edge('start', 'validation'), edge('model', 'join'), edge('validation', 'join')],
  }
  const heights = { file: 183, validation: 260 }
  const result = arrangeWorkflow(original, heights)
  const [join, file, llm, start, validation, standalone] = result.nodes.map(item => item.position!)
  assert.ok(start.x < file.x && file.x < llm.x && llm.x < join.x)
  assert.equal(file.x, validation.x)
  assert.ok(file.y + heights.file < validation.y || validation.y + heights.validation < file.y)
  assert.ok(standalone.y > Math.max(file.y + heights.file, validation.y + heights.validation))
  assert.equal(result.edges, original.edges)
  assert.deepEqual(result.nodes.map(({ position: _position, ...item }) => item), original.nodes)
  assert.ok(original.nodes.every(item => item.position === undefined))
  assert.equal(arrangeWorkflow(result, heights), result)
})

test('带环和无效连线的工作流草稿仍可整理', () => {
  const graph = {
    nodes: [node('start', 'start'), node('c'), node('b'), node('a'), node('following')],
    edges: [edge('a', 'b'), edge('b', 'c'), edge('c', 'a'), edge('b', 'following'), edge('missing', 'a')],
  }
  const result = arrangeWorkflow(graph, {})
  const [start, c, b, a, following] = result.nodes.map(item => item.position!)
  assert.ok(start.y < c.y && c.x < a.x && a.x < b.x && b.x < following.x)
  assert.equal(result.edges, graph.edges)
})

test('适应画布将不同高度和负坐标的节点放在可见区域内', () => {
  const nodes = [
    { ...node('start'), position: { x: -100, y: -200 } },
    { ...node('llm'), position: { x: 640, y: 300 } },
  ]
  const viewport = { width: 840, height: 580 }
  const heights = { llm: 250 }
  const view = fitWorkflow(nodes, heights, viewport)
  assert.ok(view.zoom > MIN_ZOOM && view.zoom < 1)
  for (const { id, position } of nodes) {
    assert.ok(view.x + position.x * view.zoom > 0)
    assert.ok(view.y + position.y * view.zoom > 0)
    assert.ok(view.x + (position.x + NODE_W) * view.zoom < viewport.width)
    assert.ok(view.y + (position.y + (id === 'llm' ? heights.llm : NODE_H)) * view.zoom < viewport.height)
  }
  assert.equal(fitWorkflow(nodes.slice(0, 1), heights, viewport).zoom, 1)
  assert.equal(fitWorkflow(nodes, heights, { width: 0, height: 0 }).zoom, 1)
})

test('手机适应画布时能看到长流程两端，向下滚动不会反向放大', () => {
  const nodes = Array.from({ length: 7 }, (_, i) => ({
    ...node(String(i)), position: { x: i * 340, y: 40 },
  }))
  const view = fitWorkflow(nodes, {}, { width: 390, height: 560 })
  assert.ok(view.zoom > 0 && view.zoom < MIN_ZOOM)
  assert.ok(view.x >= 0 && view.x + (6 * 340 + NODE_W) * view.zoom <= 390)
  const anchor = { x: 170, y: 220 }
  assert.equal(zoomView(view, view.zoom / 1.2, anchor).zoom, view.zoom)
  assert.equal(zoomView(view, view.zoom * 1.2, anchor).zoom, view.zoom * 1.2)
})

test('添加节点时贴齐网格并避开实测高度的已有节点', () => {
  const nodes = [{ ...node('tall'), position: { x: 0, y: 0 } }]
  const next = workflowNodePosition(nodes, { tall: 320 }, { x: NODE_W / 2, y: 200 })
  assert.equal(next.x / GRID_SIZE, Math.round(next.x / GRID_SIZE))
  assert.equal(next.y / GRID_SIZE, Math.round(next.y / GRID_SIZE))
  assert.ok(next.x >= NODE_W || next.x + NODE_W <= 0 || next.y >= 320 || next.y + NODE_H <= 0)
  assert.deepEqual(workflowNodePosition([], {}, { x: 200, y: 200 }), { x: 80, y: 160 })
})

test('从视口坐标反推画布坐标时先抵消平移再缩放', () => {
  const point = { x: 100, y: 80 }
  assert.deepEqual(boardPoint({ x: 24, y: -12, zoom: 2 }, point), { x: 38, y: 46 })
  assert.deepEqual(boardPoint({ x: -40, y: 120, zoom: 0.5 }, point), { x: 280, y: -80 })
})

test('围绕锚点放大或缩小时锚点下方的画布坐标保持不变', () => {
  const view = { x: -40, y: 20, zoom: 0.5 }
  const anchor = { x: 100, y: 80 }
  assert.deepEqual(zoomView(view, 1.5, anchor), { x: -320, y: -100, zoom: 1.5 })
  assert.deepEqual(zoomView(view, 0.25, anchor), { x: 30, y: 50, zoom: 0.25 })
  for (const zoom of [0.25, 1.5]) {
    assert.deepEqual(boardPoint(zoomView(view, zoom, anchor), anchor), boardPoint(view, anchor))
  }
  assert.deepEqual(view, { x: -40, y: 20, zoom: 0.5 })
})

test('缩放请求在上下限外时用实际缩放值计算锚点位置', () => {
  const view = { x: 20, y: -20, zoom: 1 }
  const anchor = { x: 100, y: 80 }
  assert.deepEqual(zoomView(view, 0.1, anchor), { x: 80, y: 55, zoom: MIN_ZOOM })
  assert.deepEqual(zoomView(view, 4, anchor), { x: -60, y: -120, zoom: MAX_ZOOM })
})

test('两条折回分支沿不同的水平线返回并避开上下两排节点', () => {
  const branch = { ...node('intent', 'intent_recognition'), position: { x: 520, y: 0 } }
  const kb = { ...node('kb'), position: { x: 0, y: 260 } }
  const reply = { ...node('reply'), position: { x: 260, y: 260 } }
  const search = edge('intent', 'kb'), direct = edge('intent', 'reply')
  const graph = { nodes: [branch, kb, reply], edges: [direct, search] }
  const routes = workflowEdgeRoutes(graph, { intent: 123, kb: 124, reply: 100 })
  const outer = routes.get(search)!, inner = routes.get(direct)!
  assert.ok(outer.label.y > 123 && inner.label.y < 260)
  assert.ok(inner.label.y - outer.label.y >= 30)
  assert.ok(outer.label.x < inner.label.x)
  assert.match(outer.d, /^M752,61.5.* L0,322$/)
  assert.match(inner.d, /^M752,61.5.* L260,310$/)
})

test('跨过中间节点的连线绕开卡片，相邻连线继续直达', () => {
  const branch = { ...node('intent'), position: { x: 0, y: 100 } }
  const kb = { ...node('kb'), position: { x: 340, y: 100 } }
  const reply = { ...node('reply'), position: { x: 680, y: 100 } }
  const search = edge('intent', 'kb'), direct = edge('intent', 'reply')
  const routes = workflowEdgeRoutes({ nodes: [branch, kb, reply], edges: [direct, search] }, {})
  assert.match(routes.get(search)!.d, / C/)
  const bypass = routes.get(direct)!
  assert.match(bypass.d, /^M232,148.* L680,148$/)
  assert.doesNotMatch(bypass.d, / C/)
  assert.ok(bypass.label.x > kb.position.x && bypass.label.x < kb.position.x + NODE_W)
  assert.ok(bypass.label.y <= kb.position.y - 12 || bypass.label.y >= kb.position.y + NODE_H + 12)
})
