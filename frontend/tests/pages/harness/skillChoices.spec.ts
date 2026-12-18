import { strict as assert } from 'node:assert'
import { test } from 'node:test'
import type { Grant } from '@/api/harness'
import { effectiveGrants, skillChoices } from '@/pages/harness/skillChoices'
import { checkRun, InvalidRun } from '@/pages/harness/runStream'

const app: Grant = { id: '11', target: '5', scope: 'app', skill_id: '2', version_id: '201' }
const conversation: Grant = { id: '12', target: '6', scope: 'conversation', skill_id: '2', version_id: '204' }

test('同一技能优先本会话授权，提交仅带技能标识、版本和范围', () => {
  for (const rows of [[app, conversation], [conversation, app]]) {
    const chosen = effectiveGrants(rows)
    assert.equal(chosen.size, 1)
    assert.equal(chosen.get('2'), conversation)
    assert.deepEqual(skillChoices(Array.from(chosen.values()), ['3']), {
      personal_skills: [{ skill_id: '2', version_id: '204', scope: 'conversation' }],
      excluded_skills: ['3'],
    })
  }
  assert.deepEqual(skillChoices([], []), {})
})

test('运行快照拒绝非法脚本路径类型和技能名称列表', () => {
  const run = { run_id: '1', origin: 'plaza', conversation_id: '2', status: 'waiting_approval', query: 'hi', revision: 4, last_seq: 4 }
  for (const fields of [{ skill_path: {} }, { loaded_skills: ['title', false] }, { draft_id: 123 }]) {
    assert.throws(() => checkRun({ ...run, steps: [{ position: 1, ...fields }] } as never, 'plaza'), InvalidRun)
  }
})
