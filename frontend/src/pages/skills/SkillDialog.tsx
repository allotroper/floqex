import { useEffect, useLayoutEffect, useRef, useState, type FormEvent } from 'react'
import { X } from 'lucide-react'
import { getApiErrorMessage } from '@/api/client'
import { harnessFailure } from '@/api/harness'
import { scopeLabels, sourceLabels, skillsApi, type DraftScope, type Skill, type SkillDetail } from '@/api/skills'
import ConfirmDialog from '@/components/ConfirmDialog'
import Select from '@/components/Select'
import { showToast } from '@/utils/toast'
import { ContentForm, emptyContent, Preview, UploadField, validateContent } from './SkillContent'
import SkillReferences from './SkillReferences'
import SkillDependencies from './SkillDependencies'

interface Props {
  workspaceId: string
  canManage: boolean
  row?: Skill
  scope: DraftScope
  mode: 'create' | 'import' | 'detail'
  onUpdate: (row: Skill, action: 'review' | 'archive' | 'close') => void
  onClose: () => void
  onReload: () => void
}

type Action = 'save' | 'publish' | 'enable' | 'archive' | 'revoke' | 'submit'

export default function SkillDialog({ workspaceId, canManage, row, scope, mode, onUpdate, onClose, onReload }: Props) {
  const dialog = useRef<HTMLDialogElement>(null)
  const mounted = useRef(false)
  const locked = useRef(false)
  const [detail, setDetail] = useState<SkillDetail>()
  const [published, setPublished] = useState(false)
  const [editing, setEditing] = useState(mode !== 'detail')
  const [target, setTarget] = useState<DraftScope>(scope)
  const [value, setValue] = useState(emptyContent)
  const [file, setFile] = useState<File>()
  const [error, setError] = useState('')
  const [busy, setBusy] = useState(false)
  const [stale, setStale] = useState(false)
  const [confirm, setConfirm] = useState<Exclude<Action, 'save'> | 'discard'>()

  useLayoutEffect(() => {
    const el = dialog.current!
    el.showModal()
    mounted.current = true
    return () => { mounted.current = false; el.close() }
  }, [])

  useEffect(() => {
    if (!row) return
    const controller = new AbortController()
    skillsApi(workspaceId).detail(row, controller.signal).then(next => {
      if (controller.signal.aborted) return
      setDetail(next)
      setPublished(!next.draft)
    }).catch(e => {
      if (!controller.signal.aborted) setError(getApiErrorMessage(e, '无法读取技能详情'))
    })
    return () => controller.abort()
  }, [workspaceId, row])

  const item = detail?.skill
  const view = published ? detail?.published : detail?.draft
  const personal = item?.scope === 'personal'
  const editable = personal || (item?.scope === 'workspace' && canManage)
  const uploading = mode === 'import'
  const unchanged = !!item && value === view
  const title = uploading ? '导入技能' : !row ? '创建技能' : editing ? '编辑技能' : '技能详情'
  const descriptions: Record<NonNullable<typeof confirm>, [string, string]> = {
    archive: ['删除技能', '删除后，草稿和已发布版本都将不可用，已绑定该技能的任务可能失败。'],
    discard: ['放弃修改', '尚未保存的修改将丢失。'],
    enable: item?.enabled ? ['停用技能', '停用后，所有版本都将不可用，已绑定该技能的任务可能失败。']
      : ['重新启用', '将重新开放已发布的版本，草稿内容保持不变。'],
    publish: personal ? ['确认启用', '将保存为新的个人版本，只有你能在广场对话中选择使用。']
      : ['确认发布', '工作空间成员将能查看并使用此版本。跟随最新版本的智能体和工作流会在新任务中使用它。'],
    revoke: ['撤销脚本授权', '此技能所有版本记住的脚本授权都将清除，下次执行需重新确认。'],
    submit: ['提交到工作空间', '已启用版本的正文、资料和脚本将复制成工作空间草稿，管理员审核发布后团队可用。个人草稿和授权保持私有。'],
  }

  function close() {
    if (busy) return
    if (editing && (file || value !== (detail?.draft ?? detail?.published ?? emptyContent))) setConfirm('discard')
    else onClose()
  }

  async function perform(action: Action) {
    if (locked.current || stale) return
    setConfirm(undefined)
    setError('')
    locked.current = true
    setBusy(true)
    const client = skillsApi(workspaceId)
    try {
      if (action === 'save') {
        const saved = uploading && file ? await client.upload(target, file) : await client.save(target, value, item)
        if (!mounted.current) return
        if (!saved.has_draft || saved.scope !== (item?.scope ?? target) || (item && saved.revision !== item.revision + 1)) {
          throw new Error('未能确认草稿保存结果，请重新加载核对')
        }
        showToast('已保存草稿，核对内容后再' + (saved.scope === 'personal' ? '启用' : '发布'), 'success')
        onUpdate(saved, 'review')
      } else if (item) {
        if (action === 'revoke') {
          await client.revoke(item)
          if (mounted.current) showToast('已撤销脚本授权', 'success')
          return
        }
        if (action === 'submit') {
          const copy = await client.submit(item)
          if (!mounted.current) return
          if (copy.scope !== 'workspace' || !copy.has_draft || copy.enabled) throw new Error('请重新加载核对提交结果')
          showToast('已提交至工作空间，等待管理员审核', 'success')
          onReload()
          return
        }
        const result = action === 'publish' ? await client.publish(item) :
          action === 'enable' ? await client.enable(item, !item.enabled) : await client.archive(item)
        if (!mounted.current) return
        if (result.revision !== item.revision + 1 || (action === 'publish' && (!result.enabled || !result.version_id || result.has_draft)) ||
          (action === 'enable' && result.enabled === item.enabled) || (action === 'archive' && result.enabled)) {
          throw new Error('未能确认操作结果，请重新加载核对')
        }
        showToast(action === 'archive' ? '已删除技能' : action === 'publish' && !personal ? '发布成功' :
          result.enabled ? '已启用技能' : '已停用技能', 'success')
        onUpdate(result, action === 'archive' ? 'archive' : 'close')
      }
    } catch (e) {
      if (!mounted.current) return
      const status = harnessFailure(e)
      if ([0, 401, 403, 404, 409].includes(status)) setStale(true)
      setError(getApiErrorMessage(e, '操作未完成，请重试'))
    } finally {
      locked.current = false
      if (mounted.current) setBusy(false)
    }
  }

  function save(event: FormEvent) {
    event.preventDefault()
    if (busy || !editing || unchanged) return
    if (uploading) {
      if (!file || !/^(SKILL\.md|.+\.zip)$/i.test(file.name)) return setError('请选择 SKILL.md 或 ZIP 文件。')
      if (!file.size || file.size > 524288) return setError('请选择不超过 512 KiB 的非空文件。')
    } else {
      const reason = validateContent(value)
      if (reason) return setError(reason)
    }
    void perform('save')
  }

  return <dialog className="modal resource-dialog skill-dialog" ref={dialog} aria-labelledby="skill-title"
    onCancel={e => { e.preventDefault(); if (confirm) setConfirm(undefined); else close() }}>
    <form autoComplete="off" onSubmit={save}>
      <header><h2 id="skill-title">{title}</h2>
        <button type="button" className="modal-close" aria-label="关闭" disabled={busy} onClick={close}><X size={18} /></button>
      </header>
      <div className="skill-dialog-body" key={editing ? 'edit' : 'view'}>
        <fieldset disabled={busy}>
          {editing ? <>
            {!item && canManage && <div className="form-group">
              <label htmlFor="skill-scope">技能范围</label>
              <Select id="skill-scope" aria-label="技能范围" value={target} onChange={v => setTarget(v === 'workspace' ? 'workspace' : 'personal')}
                options={[{ label: '个人 · 仅自己可用', value: 'personal' }, { label: '工作空间 · 发布后团队可用', value: 'workspace' }]} />
            </div>}
            {!item && !canManage && <small>先保存为个人草稿，确认启用后可在广场使用。</small>}
            {uploading ? <UploadField file={file} onChange={next => { setFile(next); setError('') }} />
              : <ContentForm workspaceId={workspaceId} value={value} change={next => { setValue(next); if (!stale) setError('') }} />}
          </> : item && view ? <>
            <div className="skill-view-bar">
              <span>{scopeLabels[item.scope]} · {sourceLabels[item.source]}</span>
              {detail?.draft && detail.published ? <div className="skill-version">
                <button type="button" aria-pressed={!published} onClick={() => setPublished(false)}>草稿</button>
                <button type="button" aria-pressed={published} onClick={() => setPublished(true)}>已发布</button>
              </div> : <span>{detail?.draft ? '草稿' : item.enabled ? '已启用' : '已停用'}</span>}
            </div>
            {!published && <small className="skill-note">
              {item.source === 'agent' ? '请核对智能体生成的内容，确认可以复用且不含敏感信息。' : '请核对指令、资料和脚本，确认内容可信。'}
              {personal ? '启用后仅你自己可用。' : '发布后工作空间成员可用。'}
            </small>}
            <Preview content={view} previous={!published ? detail?.published : undefined} />
            <SkillDependencies workspaceId={workspaceId} ids={view.required_tool_ids ?? []}
              previous={!published && detail?.published ? detail.published.required_tool_ids ?? [] : undefined} />
            {!personal && item.version_id && <SkillReferences workspaceId={workspaceId} row={item} />}
            {personal && published && <div className="skills-actions">
              {item.enabled && <button type="button" className="btn btn-secondary" onClick={() => setConfirm('submit')}>提交到工作空间</button>}
              {Object.keys(view.files).some(path => path.startsWith('scripts/')) &&
                <button type="button" className="btn btn-secondary" onClick={() => setConfirm('revoke')}>撤销脚本授权</button>}
            </div>}
          </> : !error && <p role="status">加载技能中…</p>}
        </fieldset>
      </div>
      {error && <div role="alert" className="error-msg">{error}</div>}
      <footer className="skills-actions" key={editing ? 'edit-actions' : 'view-actions'}>
        {stale || (error && row && !item) ? <button type="button" className="btn btn-secondary"
          onClick={() => editing ? setConfirm('discard') : onReload()}>重新加载</button>
          : editing ? <>
            <button type="button" className="btn btn-secondary" disabled={busy} onClick={close}>取消</button>
            <button type="submit" className="btn btn-primary" disabled={busy || unchanged || (uploading && !file)}>
              {busy ? '保存中…' : uploading ? '导入为草稿' : '保存草稿'}</button>
          </> : item && view && editable ? <>
            <button type="button" className="btn btn-danger" disabled={busy} onClick={() => setConfirm('archive')}>删除</button>
            {(detail?.draft == null || !published) && <button type="button" disabled={busy} className="btn btn-secondary"
              onClick={() => { setEditing(true); setValue(view); setError('') }}>编辑</button>}
            {published ? <button type="button" className="btn btn-secondary" disabled={busy} onClick={() => setConfirm('enable')}>
              {item.enabled ? '停用' : '重新启用'}</button>
              : <button type="button" className="btn btn-primary" disabled={busy} onClick={() => setConfirm('publish')}>
                {personal ? '启用技能' : '发布技能'}</button>}
          </> : <button type="button" className="btn btn-secondary" onClick={close}>关闭</button>}
      </footer>
    </form>
    {confirm && <ConfirmDialog open title={descriptions[confirm][0] + '？'}
      description={(confirm !== 'discard' && view ? '「' + view.name + '」' : '') + descriptions[confirm][1]}
      variant={confirm === 'archive' || confirm === 'discard' ? 'danger' : 'primary'}
      confirmText={descriptions[confirm][0]} onCancel={() => setConfirm(undefined)}
      onConfirm={() => {
        if (confirm === 'discard') { if (stale) onReload(); else onClose() }
        else void perform(confirm)
      }} />}
  </dialog>
}
