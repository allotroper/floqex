import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import type { Role } from '@/api/harness'
import type { SkillBinding } from '@/api/skills'
import { sameSettings } from '@/pages/harness/RoleSettings'
import { validateContent } from '@/pages/skills/SkillContent'

test('角色保存后核对技能版本、加载方式和创建草稿的权限', () => {
  const binding: SkillBinding = { skill_id: '2018301813663580001', version_id: '2018301813663580002', mode: 'on_demand' }
  const old: Role = { id: 'root', name: '主智能体', model_id: '', provider_id: '', prompt: '', required: true }
  const role = { ...old, skill_bindings: [binding], allow_skill_drafts: true }
  assert.ok(sameSettings(old, { ...old, skill_bindings: [], allow_skill_drafts: false }))
  assert.ok(sameSettings(role, { ...role, skill_bindings: [{ ...binding, follow_latest: false }] }))
  assert.equal(sameSettings(role, { ...role, allow_skill_drafts: false }), false)
  assert.equal(sameSettings(role, { ...role, skill_bindings: [] }), false)
  for (const patch of [{ version_id: '2018301813663580003' }, { mode: 'always' }, { follow_latest: true }] as const) {
    assert.equal(sameSettings(role, { ...role, skill_bindings: [{ ...binding, ...patch }] }), false)
  }
})

test('技能草稿按字符限制名称，按 UTF-8 字节数限制正文及附件', () => {
  const content = { name: '文'.repeat(80), description: '核对文案', body: '文'.repeat(5461) + 'a', files: {} }
  assert.equal(validateContent(content), undefined)
  assert.ok(validateContent({ ...content, name: content.name + '字' }))
  assert.ok(validateContent({ ...content, body: content.body + 'b' }))
  assert.ok(validateContent({ ...content, description: '   ' }))
  assert.ok(validateContent({ ...content, files: { 'scripts/main.py': ' ' } }))
  const files = Object.fromEntries([1, 2, 3, 4].map(n => ['references/' + n + '.md', 'a'.repeat(32768)]))
  assert.equal(validateContent({ ...content, files }), undefined)
  assert.ok(validateContent({ ...content, files: { ...files, 'assets/data.txt': 'x' } }))
})

test('技能依赖仅接受最多 16 个不重复的 MCP 工具 ID，空数组可显式清空', () => {
  const content = { name: '周报', description: '按日程整理', body: '核对日程', files: {} }
  const validate = (required_tool_ids: string[]) => validateContent({ ...content, required_tool_ids })
  const ids = Array.from({ length: 16 }, (_, index) => String(index + 1))
  assert.equal(validate([]), undefined)
  assert.equal(validate(ids), undefined)
  assert.ok(validate([...ids, '17']))
  assert.ok(validate(['1', '1']))
  assert.ok(validate(['tool_name']))
  assert.ok(validate(['01']))
})
