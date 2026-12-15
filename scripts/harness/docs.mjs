import { existsSync, readFileSync, readdirSync } from 'node:fs'
import { dirname, join, resolve, sep } from 'node:path'

const sections = {
  proposed: ['Problem', 'Proposal', 'Alternatives considered', 'Acceptance criteria', 'Risks'],
  implemented: ['Problem', 'Decision', 'Alternatives considered', 'Consequences', 'Verification'],
  rejected: ['Problem', 'Proposal', 'Alternatives considered'],
}

function requireRule(condition, file, message) {
  if (!condition) throw new Error(`${file}: ${message}`)
}

function validDate(value) {
  const date = new Date(value)
  return /^\d{4}-\d{2}-\d{2}$/.test(value) && !isNaN(date) && date.toISOString().startsWith(value)
}

export function checkNote(file, text, classes) {
  const parts = file.split('/')
  const [state, topic, name] = parts
  const date = name?.slice(0, 10)
  requireRule(parts.length === 3 && classes.includes(topic) && validDate(date) &&
    /^-[a-z0-9]+(?:-[a-z0-9]+)*\.md$/.test(name.slice(10)), file, '笔记路径或类别无效')
  const [title, blank, status, archived] = text.split('\n')
  requireRule(/^# Agent Note: \S/.test(title) && blank === '', file, '缺少 Agent Note 题头')
  if (state === 'archived') {
    requireRule(status === 'Status: implemented' && archived?.startsWith('Archived: ') &&
      validDate(archived.slice(10)) && archived.slice(10) >= date, file, '归档状态或日期无效')
    return
  }
  requireRule(Object.hasOwn(sections, state) && (state === 'rejected'
    ? /^Status: rejected — \S/.test(status)
    : status === `Status: ${state}`), file, '状态与路径不符或缺少否决原因')

  const blocks = text.split(/^## /m).slice(1)
  let index = -1
  for (const heading of sections[state]) {
    index = blocks.findIndex((block, i) => i > index && block.startsWith(heading + '\n') && block.slice(heading.length).trim())
    requireRule(index !== -1, file, `章节缺失、为空或顺序错误 — ${heading}`)
  }
  if (state === 'implemented') {
    requireRule(!/^## (Proposal|Plan|Acceptance criteria|Risks)$/m.test(text), file, '请将提案改写为已实现的决策')
  }
}

// The harness uses inline Markdown links and one-line skill metadata.
export function checkDocs(root, classes) {
  const dir = join(root, '.agents')
  const read = path => readFileSync(join(root, path), 'utf8').replaceAll('\r\n', '\n')
  const guide = read('.agents/README.md')
  for (const name of readdirSync(join(dir, 'skills'), { withFileTypes: true })) {
    if (!name.isDirectory()) continue
    const path = `skills/${name.name}/SKILL.md`
    const body = read(`.agents/${path}`)
    const header = body.match(/^---\nname: (floqex-[a-z0-9]+(?:-[a-z0-9]+)*)\ndescription: \S[^\n]*\n---\n/)
    requireRule(header && header[1] === name.name && name.name.length <= 64 && body.slice(header[0].length).trim(),
      path, '检查技能名称、描述和正文')
    requireRule(guide.includes(`](${path})`), path, '缺少 .agents/README.md 入口')
  }

  const docs = readdirSync(dir, { recursive: true }).filter(f => f.endsWith('.md'))
  for (const file of ['AGENTS.md', ...docs.map(f => '.agents/' + f.split(sep).join('/'))]) {
    const text = read(file).replace(/^```[^\n]*\n[\s\S]*?^```[ \t]*$/gm, '')
    if (file.startsWith('.agents/notes/') && !file.endsWith('/AGENTS.md') &&
        file !== '.agents/notes/README.md' && !file.startsWith('.agents/notes/templates/')) {
      checkNote(file.slice('.agents/notes/'.length), text, classes)
      if (file.startsWith('.agents/notes/archived/')) continue
    }
    for (const [, link] of text.matchAll(/\[[^\]\n]*\]\(([^)\n]+)\)/g)) {
      if (/^(https?:|mailto:|#)/.test(link)) continue
      const target = resolve(root, dirname(file), link.split('#')[0])
      requireRule(!link.startsWith('/') && target.startsWith(root + sep) && existsSync(target), file, `无效仓库链接 ${link}`)
    }
  }
}
