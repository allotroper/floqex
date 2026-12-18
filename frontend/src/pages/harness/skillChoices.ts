import type { Grant, PersonalSelection, SkillChoices } from '@/api/harness'

export function effectiveGrants(rows: Grant[]) {
  const bySkill = new Map<string, Grant>()
  for (const row of rows) {
    if (!bySkill.has(row.skill_id) || row.scope === 'conversation') bySkill.set(row.skill_id, row)
  }
  return bySkill
}

// Keep grant IDs, display names and object fields out of the request.
export function skillChoices(selected: PersonalSelection[], skipped: string[]): SkillChoices {
  const choices: SkillChoices = {}
  if (selected.length) choices.personal_skills = selected.map(({ skill_id, version_id, scope }) => ({ skill_id, version_id, scope }))
  if (skipped.length) choices.excluded_skills = skipped
  return choices
}
