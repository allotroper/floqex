import assert from 'node:assert/strict'
import test from 'node:test'
import { renderToStaticMarkup } from 'react-dom/server'
import { api } from '@/api/client'
import { harnessApi, type HarnessDraft, type Role, type WorkflowBinding } from '@/api/harness'
import NodeFields, { nodeIDs } from '@/pages/harness/NodeFields'
import { sameSettings } from '@/pages/harness/RoleSettings'
import { draftAcceptsImages, manualMenu, newBinding, sameWorkflowBindings } from '@/pages/harness/workflowBindings'

const root: Role = { id: 'root', name: '总编', prompt: '', model_id: '', provider_id: '', required: true }
const child: Role = { ...root, id: 'role_1', name: '校对', app_id: '32' }
const flow: WorkflowBinding = { id: 'wf_1', name: '审核', app_id: '37', node_id: 'check' }
const draft: HarnessDraft = {
  revision: 2, root_role: root, roles: [child],
  delegations: [{ from: root.id, to: child.id, workflows: [flow] }], layout: {}, failure_policy: 'required',
  limits: { max_children: 4, max_steps: 16, max_depth: 3 },
}

test('主智能体名称和节点 ID 只读，子角色和工作流均可编辑和生成节点 ID', () => {
  const render = (node: Role | WorkflowBinding) =>
    renderToStaticMarkup(<NodeFields node={node} draft={draft} onChange={() => assert.fail()} />)
  for (const node of [root, { ...root, node_id: '' }, { ...root, node_id: 'chief' }]) {
    const html = render(node)
    assert.equal(html.match(/<input[^>]*readonly/gi)?.length, 2)
    assert.ok(html.includes(`value="${node.node_id || node.id}"`))
    assert.doesNotMatch(html, /恢复默认|生成节点 ID/)
  }
  for (const node of [child, flow]) {
    for (const node_id of [undefined, '', 'editor']) {
      const html = render({ ...node, node_id })
      assert.doesNotMatch(html, /readonly|恢复默认|默认使用/i)
      assert.match(html, /节点 ID.*<button type="button" aria-label="生成节点 ID"/s)
      const input = html.match(/<input id="he-node-id"[^>]*>/)?.[0] ?? ''
      assert.ok(input.includes(`value="${node_id ?? node.id}"`))
      assert.doesNotMatch(input, /placeholder=/)
    }
    assert.match(render({ ...node, node_id: 'start' }), /aria-invalid="true".*开始/s)
    assert.match(render({ ...node, node_id: 'end' }), /aria-invalid="true".*结束/s)
    for (const node_id of ['root', 'bad.id', 'temp:3', '中', 'a b', 'a'.repeat(65)]) {
      assert.ok(nodeIDs(draft).error({ ...node, node_id }))
    }
    for (const node_id of ['', 'Review-team_1', 'x'.repeat(64)]) {
      assert.equal(nodeIDs(draft).error({ ...node, node_id }), '')
    }
  }
  assert.match(render({ ...child, node_id: 'check' }), /aria-invalid="true".*审核/s)
  assert.match(render({ ...flow, node_id: child.id }), /aria-invalid="true".*校对/s)
  assert.equal(sameSettings({ ...root, node_id: 'chief' }, root), false)
  assert.equal(sameSettings({ ...root, node_id: '' }, root), true)
  assert.equal(sameSettings({ ...root, node_id: 'root' }, root), true)
})

test('主角色、引用角色、工作流的图片授权分别校验，未选手动入口不开放图片输入', () => {
  assert.equal(draftAcceptsImages(draft), false)
  for (const role of [child, root]) {
    assert.equal(sameSettings({ ...role, receive_images: true }, role), false)
    assert.equal(sameSettings({ ...role, receive_documents: true }, role), false)
    assert.equal(sameSettings({ ...role, allow_image_history: true }, role), false)
    assert.equal(sameSettings({ ...role, receive_images: false, allow_image_history: false }, role), true)
  }
  assert.equal(draftAcceptsImages({ ...draft, roles: [{ ...child, receive_images: true }] }), true)
  assert.equal(draftAcceptsImages({ ...draft, roles: [{ ...child, allow_image_history: true }] }), false)
  const manual = [{ ...flow, forward_images: true, follow_latest: true }]
  assert.equal(draftAcceptsImages({ ...draft, workflows: { manual } }), false)
  assert.equal(manualMenu({ manual }, [{ app_id: flow.app_id, version_id: '1', current: true, name: '审核' }])[0].accepts_images, true)
  const changed = structuredClone(draft)
  changed.delegations[0].workflows![0].forward_documents = true
  assert.equal(sameWorkflowBindings(draft, changed), false)
  assert.equal(draftAcceptsImages(changed), false)
  changed.delegations[0].workflows![0].forward_images = true
  assert.equal(draftAcceptsImages(changed), true)
  assert.equal(sameWorkflowBindings(draft, changed), false)
})

test('生成节点 ID 跳过画布中已用的 ID、当前编辑值和自身内部 ID', t => {
  let byte = 7
  t.mock.method(crypto, 'getRandomValues', (bytes: Uint8Array) => bytes.fill(byte++))
  const ids = nodeIDs({ ...draft, roles: [{ ...child, node_id: 'node_07070707' }] })
  const editing = { ...flow, node_id: 'node_08080808', id: 'node_09090909' }
  assert.equal(ids.generate(editing), 'node_0a0a0a0a')
  assert.equal(ids.generate(child), 'node_0b0b0b0b')
})

test('全图共享节点 ID，手动入口跟随源节点，复制工作流时不复制自定义 ID', () => {
  const row = (id: string) => ({ ...flow, id, node_id: 'public_' + id })
  const layout: HarnessDraft = {
    ...draft, pending_workflows: [{ workflows: [{ ...row('dangling'), node_id: 'role_2' }] }],
    root_role: { ...root, workflows: { post: [row('after')] } },
    workflows: { pre: [row('before')], tools: [row('shared')], manual: [row('solo'),
      { ...row('linked'), source_binding_id: flow.id, node_id: flow.node_id }] },
  }
  const ids = nodeIDs(layout)
  assert.equal(ids.nextRoleNumber(), 3)
  for (const node_id of ['role_2', 'public_after', 'public_before', 'public_shared', 'public_solo', 'check']) {
    assert.ok(ids.error({ ...child, node_id }))
  }
  assert.equal(ids.error(flow), '')
  assert.equal(ids.error(root), '')
  assert.equal(newBinding('tools', { app_id: flow.app_id, current: true, name: '审校', version_id: '1' }, flow).node_id, undefined)
  const changed = structuredClone(layout)
  changed.workflows!.manual![1].node_id = 'derived'
  assert.ok(sameWorkflowBindings(layout, changed))
  changed.delegations[0].workflows![0].node_id = 'verify'
  assert.ok(!sameWorkflowBindings(layout, changed))
  changed.delegations[0].workflows![0].node_id = ''
  const reset = structuredClone(changed)
  delete reset.delegations[0].workflows![0].node_id
  assert.ok(sameWorkflowBindings(changed, reset))
})

test('保存节点 ID 不改写连线，清空与省略节点 ID 分别提交', async t => {
  const config: HarnessDraft = { ...draft, root_role: { ...root, node_id: 'coordinator' }, roles: [{ ...child, node_id: 'editor' }],
    workflows: { manual: [{ ...flow, id: 'chat', source_binding_id: flow.id }] } }
  const puts = t.mock.method(api, 'put', async () => ({}))
  const client = harnessApi('10', '21')
  await client.save(config)
  await client.save({ ...config, roles: [{ ...child, node_id: '' }] })
  await client.save({ ...config, roles: [child] })
  const [saved, reset, unchanged] = puts.mock.calls.map(c => c.arguments[1] as HarnessDraft)
  assert.deepEqual(saved.root_role, config.root_role)
  assert.deepEqual(saved.roles, config.roles)
  assert.deepEqual(saved.delegations, config.delegations)
  assert.equal(saved.workflows?.manual?.[0].node_id, undefined)
  assert.equal(reset.roles[0].node_id, '')
  assert.ok(!('node_id' in unchanged.roles[0]))
  assert.equal(child.node_id, undefined)
})
