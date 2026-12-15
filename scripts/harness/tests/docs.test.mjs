import assert from 'node:assert/strict'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import test from 'node:test'
import { checkDocs, checkNote } from '../docs.mjs'

test('技能必须与目录同名、可从指南发现且能访问引用的文件', t => {
  const root = mkdtempSync(join(tmpdir(), 'floqex-docs-'))
  t.after(() => rmSync(root, { recursive: true, force: true }))
  const path = 'skills/floqex-demo/SKILL.md'
  const guide = join(root, '.agents/README.md')
  const skill = join(root, '.agents', path)
  mkdirSync(join(root, '.agents/skills/floqex-demo'), { recursive: true })
  writeFileSync(join(root, 'AGENTS.md'), '# Test\n')
  writeFileSync(guide, '')
  const body = '---\nname: floqex-demo\ndescription: 演示检查\n---\n\n[规则](../../../AGENTS.md)\n'
  writeFileSync(skill, body)
  assert.throws(() => checkDocs(root, []), /缺少 .*入口/)
  writeFileSync(guide, `[Demo](${path})`)
  checkDocs(root, [])
  writeFileSync(skill, body.replace('floqex-demo', 'floqex-other'))
  assert.throws(() => checkDocs(root, []), /技能名称/)
  writeFileSync(skill, body.replace('AGENTS.md', 'missing.md'))
  assert.throws(() => checkDocs(root, []), /missing.md/)
})

test('笔记生命周期、日期、章节及归档元数据必须一致', () => {
  const check = (state, text) => checkNote(`${state}/process/2026-12-15-check.md`, text, ['process'])
  const note = '# Agent Note: 验证\n\nStatus: implemented\n\n' +
    ['Problem', 'Decision', 'Alternatives considered', 'Consequences', 'Verification'].map(h => `## ${h}\n正文\n`).join('\n')
  check('implemented', note)
  assert.throws(() => check('proposed', note), /状态与路径/)
  assert.throws(() => check('implemented', note.replace('## Verification', '## Test')), /Verification/)
  assert.throws(() => checkNote('implemented/process/2026-02-30-check.md', note, ['process']), /日期|路径/)
  assert.throws(() => check('archived', note), /归档/)
  check('archived', note.replace('implemented', 'implemented\nArchived: 2026-12-16'))
})
