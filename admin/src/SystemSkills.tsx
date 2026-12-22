import { useCallback, useRef, useState } from 'react'
import { Paperclip, Plus, Sparkles, Upload } from 'lucide-react'
import { ApiError } from './api'
import { systemCatalog, type Skill, type SkillContent } from './catalogApi'
import { CatalogDialog, CatalogList } from './Catalog'
import { useResource } from './useResource'
import { useCatalog } from './WorkspaceCatalog'
import { LoadState, Message, Toggle, useNotice } from './ui'

type Action = { kind: 'create' } | { kind: 'upload' } | { kind: 'edit' | 'publish' | 'toggle' | 'archive'; row: Skill }
type Handlers = { close: () => void; changed: (message: string) => void }

const bytes = (text: string) => new TextEncoder().encode(text).length
const blank: SkillContent = { name: '', description: '', body: '', files: {}, required_tool_ids: [] }

function validate(draft: SkillContent) {
  if (!draft.name.trim() || Array.from(draft.name.trim()).length > 80) throw new ApiError('请输入 1 到 80 个字符的技能名称。')
  if (!draft.description.trim() || Array.from(draft.description.trim()).length > 512) throw new ApiError('请输入 1 到 512 个字符的技能描述。')
  if (!draft.body.trim() || bytes(draft.body) > 16384) throw new ApiError('请填写技能正文，最多 16 KiB。')
  let total = 0
  for (const [name, text] of Object.entries(draft.files)) {
    if (!text.trim() || bytes(text) > 32768) throw new ApiError(name + ' 的内容不能为空，每个文件最多 32 KiB。')
    total += bytes(text)
  }
  if (total > 131072) throw new ApiError('所有附件合计不能超过 128 KiB。')
}

function SkillFiles({ files, change }: {
  files: SkillContent['files']
  change?: (files: SkillContent['files']) => void
}) {
  const [path, setPath] = useState('')
  const [removing, setRemoving] = useState('')
  const [error, setError] = useState('')
  const entries = Object.entries(files)

  function add() {
    const key = path.trim()
    if (bytes(key) > 160 || /[:\\]/.test(key) || key.split('/').some(part => !part || part.startsWith('.') || part !== part.trim()) ||
      !(/^scripts\/.+\.py$/.test(key) || /^(references|assets)\/.+\.(md|txt|csv|json|yaml|yml)$/i.test(key))) {
      return setError('请输入有效的相对路径，例如 references/style.md 或 scripts/main.py。')
    }
    if (entries.some(([name]) => name.toLowerCase() === key.toLowerCase())) return setError('该路径已经存在。')
    change?.({ ...files, [key]: '' })
    setPath('')
    setError('')
  }

  return <div className="skill-files">
    <strong><Paperclip size={15} />资料和脚本 · {entries.length} / 16</strong>
    {entries.map(([name, content]) => <details key={name} open>
      <summary>{name}</summary>
      <textarea aria-label={name} readOnly={!change} rows={4} spellCheck={false} value={content}
        onChange={e => change?.({ ...files, [name]: e.target.value })} />
      {change && (removing === name ? <div className="catalog-controls">
        <span>从草稿移除此文件？</span>
        <button type="button" onClick={() => setRemoving('')}>取消</button>
        <button type="button" className="danger" onClick={() => {
          const next = { ...files }
          delete next[name]
          setRemoving('')
          change(next)
        }}>确认移除</button>
      </div> : <button className="plain negative" type="button" onClick={() => setRemoving(name)}>移除文件</button>)}
    </details>)}
    {change && entries.length < 16 && <>
      <div className="catalog-controls">
        <input aria-label="文件路径" value={path} placeholder="references/style.md"
          onChange={e => { setError(''); setPath(e.target.value) }}
          onKeyDown={e => { if (e.key === 'Enter' && !e.nativeEvent.isComposing) { e.preventDefault(); add() } }} />
        <button type="button" onClick={add} disabled={!path.trim()}>添加文件</button>
      </div>
      <small>文本资料放在 references 或 assets 目录。Python 脚本放在 scripts 目录，使用 main(args) 接收参数。</small>
      <Message>{error}</Message>
    </>}
  </div>
}

function Dependencies({ ids, change }: { ids: string[]; change?: (ids: string[]) => void }) {
  const { mcp, workspace } = useCatalog()
  const load = useCallback(async (signal: AbortSignal) => workspace
    ? (await Promise.all([mcp.list(signal), systemCatalog.mcp.list(signal)])).flat()
    : mcp.list(signal), [mcp, workspace])
  const tools = useResource(load)
  const choices = new Map<string, string>()
  for (const row of tools.value ?? []) {
    const prefix = workspace ? row.scope === 'workspace' ? '本空间 · ' : '系统 · ' : ''
    for (const tool of row.tools) {
      if (row.enabled && tool.enabled && tool.policy !== 'deny') choices.set(tool.id, prefix + row.name + ' / ' + tool.name)
    }
  }
  const missing = ids.filter(id => !choices.has(id))
  return <details className="catalog-tools" open={ids.length > 0}>
    <summary>MCP 工具依赖 · {ids.length} / 16</summary>
    <small>声明依赖后，Harness 角色还需绑定相应的工具。工作流的语言模型节点只能使用无 MCP 依赖的技能。</small>
    {!tools.value ? <LoadState error={tools.error} retry={tools.retry} /> : <>
      {!ids.length && (!change || !choices.size) && <small>{change ? '当前没有可用工具。' : '没有依赖。'}</small>}
      {[...missing, ...choices.keys()].map(id => {
        const selected = ids.includes(id)
        const title = choices.get(id) || '工具不可用 · ' + id
        return change ? <Toggle key={id} title={title} hint="" value={selected} disabled={!selected && ids.length >= 16}
          change={next => change(next ? [...ids, id] : ids.filter(item => item !== id))} /> :
          selected && <p key={id}>{title}</p>
      })}
    </>}
  </details>
}

function Editor({ row, current, published, publish, close, changed }: Handlers & {
  row?: Skill
  current: SkillContent
  published?: SkillContent
  publish?: boolean
}) {
  const { skills, scopeLabel, audience } = useCatalog()
  const [draft, setDraft] = useState(current)
  const [compare, setCompare] = useState(false)
  const value = compare && published ? published : draft
  const readonly = compare || publish
  const update = (changes: Partial<SkillContent>) => setDraft(prev => ({ ...prev, ...changes }))

  async function save() {
    if (publish && row) {
      await skills.publish(row)
      changed(scopeLabel + '技能已发布并启用')
    } else {
      validate(draft)
      await skills.save({ ...draft, required_tool_ids: draft.required_tool_ids ?? [] }, row)
      changed('草稿已保存，发布后生效')
    }
  }

  return <CatalogDialog title={(publish ? '发布' : row ? '编辑' : '新建') + scopeLabel + '技能'} wide
    close={close} save={save} dirty={draft !== current} disabled={compare || (!publish && draft === current)}
    action={publish ? '确认发布' : '保存草稿'}>
    {publish ? <p className="hint warning">发布后将自动启用，{audience}的成员可以使用此技能。请核对正文、依赖和附件。</p> :
      <p className="hint">保存后仅更新草稿。已发布的内容在下次发布前保持不变。</p>}
    {published && <div className="choices">
      <button type="button" aria-pressed={!compare} onClick={() => setCompare(false)}>{publish ? '待发布' : '编辑草稿'}</button>
      <button type="button" aria-pressed={compare} onClick={() => setCompare(true)}>当前发布内容</button>
    </div>}
    <label className="field">技能名称
      <input value={value.name} readOnly={readonly} onChange={e => update({ name: e.target.value })} />
    </label>
    <label className="field">技能描述
      <input value={value.description} readOnly={readonly} placeholder="说明何时使用此技能" onChange={e => update({ description: e.target.value })} />
    </label>
    <label className="field">技能正文
      <textarea value={value.body} readOnly={readonly} rows={7} spellCheck={false} placeholder="用 Markdown 描述操作步骤、约束和输出示例"
        onChange={e => update({ body: e.target.value })} />
    </label>
    <Dependencies ids={value.required_tool_ids ?? []} change={readonly ? undefined : required_tool_ids => update({ required_tool_ids })} />
    <SkillFiles files={value.files} change={readonly ? undefined : files => update({ files })} />
  </CatalogDialog>
}

function ExistingSkill({ row, publish, close, changed }: Handlers & { row: Skill; publish: boolean }) {
  const { skills } = useCatalog()
  const load = useCallback((signal: AbortSignal) => skills.detail(row, signal), [skills, row])
  const detail = useResource(load)
  const current = detail.value?.draft ?? detail.value?.published
  if (!detail.value || !current || (publish && !detail.value.draft)) return <CatalogDialog title={row.name} close={close}>
    {detail.value ? <Message>已没有可发布的草稿，请刷新列表。</Message> : <LoadState error={detail.error} retry={detail.retry} />}
  </CatalogDialog>
  return <Editor row={detail.value.skill} current={current} published={detail.value.published} publish={publish}
    close={close} changed={changed} />
}

function ImportSkill({ close, changed }: Handlers) {
  const { skills, scopeLabel } = useCatalog()
  const [file, setFile] = useState<File>()
  const input = useRef<HTMLInputElement>(null)
  return <CatalogDialog title={'导入' + scopeLabel + '技能'} close={close} action="导入为草稿" disabled={!file} save={async () => {
    if (!file || file.size > 524288 || !file.size) throw new ApiError('请选择非空文件，最大 512 KiB。')
    await skills.upload(file)
    changed('已导入' + scopeLabel + '技能草稿')
  }}>
    <p>选择含名称、描述和正文的 SKILL.md，或包含 SKILL.md 与附件的 ZIP 文件，最大 512 KiB。</p>
    <input ref={input} hidden aria-label="技能文件" type="file" accept=".md,.zip" onChange={e => setFile(e.target.files?.[0])} />
    <button type="button" onClick={() => input.current?.click()}><Upload size={16} />{file ? '重新选择' : '选择文件'}</button>
    {file && <p className="subject">{file.name}</p>}
  </CatalogDialog>
}

function SkillDialog({ action, close, changed }: Handlers & { action: Action }) {
  const { skills, scopeLabel, audience } = useCatalog()
  if (action.kind === 'create') return <Editor current={blank} close={close} changed={changed} />
  if (action.kind === 'upload') return <ImportSkill close={close} changed={changed} />
  const row = action.row
  if (action.kind === 'edit' || action.kind === 'publish') return <ExistingSkill row={row} publish={action.kind === 'publish'}
    close={close} changed={changed} />
  const archive = action.kind === 'archive'
  const verb = archive ? '归档' : row.enabled ? '停用' : '启用'
  return <CatalogDialog title={verb + scopeLabel + '技能'} close={close} danger={archive || row.enabled}
    action={'确认' + verb} save={async () => {
      if (archive) await skills.archive(row)
      else await skills.toggle(row)
      changed(scopeLabel + '技能已' + verb)
    }}>
    <p className="subject">{row.name}</p>
    <p>{archive ? '归档后将从后台列表移除，' + audience + '的已有绑定将失效。' : row.enabled ?
      audience + '将无法使用或继续绑定该技能。' : '启用后，' + audience + '的成员可以使用已发布的内容。'}</p>
  </CatalogDialog>
}

export default function SystemSkills() {
  const { skills, scopeLabel, workspace } = useCatalog()
  const data = useResource(skills.list)
  const [action, setAction] = useState<Action>()
  const [notice, setNotice] = useNotice()
  function changed(text: string) {
    setAction(undefined)
    setNotice(text)
    data.retry()
  }
  return <>
    {notice}
    <CatalogList title={scopeLabel + '技能'} data={data} search={row => row.name + ' ' + row.description} placeholder="搜索技能名称或描述"
      hint={workspace ? '管理该工作空间的团队技能和草稿，不包含成员的个人技能。' : '已发布且启用的技能会显示在所有工作空间的「技能」列表中。'}
      actions={<>
        <button onClick={() => setAction({ kind: 'upload' })}><Upload size={16} />导入</button>
        <button className="primary" onClick={() => setAction({ kind: 'create' })}><Plus size={16} />新建技能</button>
      </>} render={row => <div className="catalog-item">
        <div className="catalog-info">
          <h2><Sparkles /><span>{row.name}</span>
            <span className={row.enabled ? 'badge' : 'badge off'}>{row.enabled ? '已启用' : row.version_id ? '已停用' : '草稿'}</span>
            {row.has_draft && row.version_id && <span className="tag">有未发布的修改</span>}
          </h2>
          <small>{row.description}</small>
        </div>
        <div className="actions">
          <button className="plain" onClick={() => setAction({ kind: 'edit', row })}>编辑</button>
          {row.has_draft && <button className="plain accent" onClick={() => setAction({ kind: 'publish', row })}>发布</button>}
          {row.version_id && <button className="plain" onClick={() => setAction({ kind: 'toggle', row })}>{row.enabled ? '停用' : '启用'}</button>}
          <button className="plain negative" onClick={() => setAction({ kind: 'archive', row })}>归档</button>
        </div>
      </div>} />
    {action && <SkillDialog action={action} close={() => setAction(undefined)} changed={changed} />}
  </>
}
