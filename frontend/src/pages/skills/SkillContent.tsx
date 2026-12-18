import { useRef, useState } from 'react'
import { ChevronRight, FileCode, FileText, Paperclip, Trash2, Upload } from 'lucide-react'
import { validToolIDs, type SkillContent } from '@/api/skills'
import ConfirmDialog from '@/components/ConfirmDialog'
import SkillDependencies from './SkillDependencies'

export const emptyContent: SkillContent = { name: '', description: '', body: '', files: {}, required_tool_ids: [] }

const bytes = (value: string) => new TextEncoder().encode(value).length

export function validateContent(value: SkillContent) {
  if (!value.name.trim() || Array.from(value.name.trim()).length > 80) return '请填写 1 到 80 个字符的技能名称。'
  if (!value.description.trim() || Array.from(value.description.trim()).length > 512) return '请填写 1 到 512 个字符的技能描述。'
  if (!value.body.trim() || bytes(value.body) > 16384) return '请填写技能正文，最多 16 KiB。'
  if (!validToolIDs(value.required_tool_ids ?? [])) return '最多选择 16 个不同的 MCP 工具。'
  if (Object.keys(value.files).length > 16) return '每个技能最多添加 16 个附件。'
  let total = 0
  for (const [path, text] of Object.entries(value.files)) {
    const size = bytes(text)
    if (!text.trim() || size > 32768) return '请检查 ' + path + '，每个附件不能为空且最多 32 KiB。'
    total += size
  }
  if (total > 131072) return '所有附件合计不能超过 128 KiB。'
}

export function UploadField({ file, onChange }: { file?: File; onChange: (value: File) => void }) {
  const input = useRef<HTMLInputElement>(null)
  return <>
    <input hidden type="file" accept=".md,.zip" aria-label="选择技能文件" ref={input}
      onChange={e => {
        const selected = e.target.files?.[0]
        if (selected) onChange(selected)
        e.target.value = ''
      }} />
    <button type="button" className="skill-upload" onClick={() => input.current?.click()}>
      <Upload size={22} />
      <strong>{file?.name || '选择 SKILL.md 或 ZIP 文件'}</strong>
      <span>{file ? '点击重新选择' : '最大 512 KiB'}</span>
    </button>
    <small>SKILL.md 的 YAML 文件头需包含 name 和 description。ZIP 可附带 references、assets 下的文本资料和 scripts 下的 Python 脚本。暂不支持声明工具或安装依赖。</small>
  </>
}

export function ContentForm({ workspaceId, value, change }: {
  workspaceId: string; value: SkillContent; change: (content: SkillContent) => void
}) {
  const [removing, setRemoving] = useState('')
  const [path, setPath] = useState('')
  const [error, setError] = useState('')
  const entries = Object.entries(value.files)

  function addFile() {
    const name = path.trim()
    if (bytes(name) > 160 || name.includes('\\') || name.includes(':') ||
      name.split('/').some(part => !part || part.startsWith('.') || part.trim() !== part) ||
      !(/^scripts\/.+\.py$/.test(name) || /^(references|assets)\/.+\.(md|txt|csv|json|yaml|yml)$/.test(name))) {
      return setError('请填写有效路径，例如 references/style.md 或 scripts/main.py。')
    }
    if (entries.some(([key]) => key.toLowerCase() === name.toLowerCase())) return setError('此路径已存在。')
    setError('')
    setPath('')
    change({ ...value, files: { ...value.files, [name]: '' } })
  }

  return <>
    <div className="form-group">
      <label htmlFor="skill-name">技能名称</label>
      <input id="skill-name" placeholder="例如，品牌文案审校" value={value.name}
        onChange={e => change({ ...value, name: e.target.value })} />
    </div>
    <div className="form-group">
      <label htmlFor="skill-description">技能描述</label>
      <input id="skill-description" placeholder="说明技能的用途，以及适合在什么情况下使用" value={value.description}
        onChange={e => change({ ...value, description: e.target.value })} />
    </div>
    <div className="form-group">
      <label htmlFor="skill-body">技能正文 · SKILL.md</label>
      <textarea id="skill-body" rows={7} value={value.body} spellCheck={false}
        placeholder="用 Markdown 写下执行步骤、约束和输出示例，无需重复填写文件头。"
        onChange={e => change({ ...value, body: e.target.value })} />
    </div>
    <SkillDependencies workspaceId={workspaceId} ids={value.required_tool_ids ?? []}
      onChange={required_tool_ids => change({ ...value, required_tool_ids })} />
    <div>
      <div className="skill-files-heading"><strong><Paperclip size={14} />资料和脚本</strong><small>{entries.length} / 16</small></div>
      {entries.map(([name, text]) => <details className="skill-file" key={name} open>
        <summary><ChevronRight size={14} />{name}</summary>
        <textarea rows={6} spellCheck={false} aria-label={name} value={text}
          placeholder={name.startsWith('scripts/') ? '编写 Python 函数 main(args)，返回可序列化的 JSON 值。' : '填写文件内容'}
          onChange={e => change({ ...value, files: { ...value.files, [name]: e.target.value } })} />
        <button type="button" className="btn btn-danger" onClick={() => setRemoving(name)}><Trash2 size={14} />移除文件</button>
      </details>)}
      {entries.length < 16 && <div className="form-group skill-add-file">
        <input aria-label="文件路径" value={path} placeholder="例如 references/style.md" onChange={e => { setPath(e.target.value); setError('') }}
          onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); addFile() } }} />
        <button type="button" className="btn btn-secondary" disabled={!path.trim()} onClick={addFile}>添加文件</button>
      </div>}
      <small>references、assets 可添加 md、txt、csv、json、yaml、yml 文本。Python 脚本放在 scripts 下，使用 main(args) 接收参数。</small>
      {error && <p role="alert" className="error-msg">{error}</p>}
    </div>
    <ConfirmDialog open={!!removing} title="移除附件？" description={'将从本次编辑中移除「' + removing + '」。'}
      onCancel={() => setRemoving('')} variant="danger" confirmText="移除"
      onConfirm={() => {
        const files = { ...value.files }
        delete files[removing]
        change({ ...value, files })
        setRemoving('')
      }} />
  </>
}

export function Preview({ content, previous }: { content: SkillContent; previous?: SkillContent }) {
  const entries = Object.entries(content.files)
  const changed: string[] = []
  if (previous) {
    if (content.name !== previous.name) changed.push('修改名称')
    if (content.description !== previous.description) changed.push('修改描述')
    if (content.body !== previous.body) changed.push('修改正文')
    const ids = content.required_tool_ids ?? []
    const old = previous.required_tool_ids ?? []
    if (ids.length !== old.length || ids.some(id => !old.includes(id))) changed.push('调整 MCP 工具依赖')
    entries.forEach(([name, text]) => {
      if (text !== previous.files[name]) changed.push((previous.files[name] ? '修改 ' : '新增 ') + name)
    })
    Object.keys(previous.files).forEach(name => { if (!content.files[name]) changed.push('移除 ' + name) })
  }
  return <section className="skill-preview">
    <h3>{content.name}</h3>
    <p>{content.description}</p>
    {previous && <small>{changed.length ? '草稿变更包括' + changed.join('、') + '。' : '与已发布内容一致。'}</small>}
    <strong><FileText size={14} />SKILL.md</strong>
    <pre>{content.body}</pre>
    {!!entries.length && <strong><Paperclip size={14} />资料和脚本 · {entries.length}</strong>}
    {entries.map(([name, text]) => <details key={name} className="skill-file">
      <summary><ChevronRight size={14} />{name.startsWith('scripts/') && <FileCode size={14} />}{name}</summary>
      <pre>{text}</pre>
    </details>)}
  </section>
}
