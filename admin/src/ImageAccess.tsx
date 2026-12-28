import { useCallback, useRef, useState } from 'react'
import { Check, ChevronLeft, ChevronRight, Plus, X } from 'lucide-react'
import type { FilePolicy, FileWorkspace } from './api'
import { pageSize, workspaces } from './catalogApi'
import { Message, Toggle } from './ui'
import { useResource } from './useResource'

const limit = 500

export interface ImageAccess {
  enabled: boolean
  restricted: boolean
  spaces: FileWorkspace[]
}

export function imageAccess(policy: FilePolicy): ImageAccess {
  const names = policy.chat_image_workspace_names ?? {}
  return {
    enabled: policy.chat_images_enabled,
    restricted: policy.chat_images_workspaces.length > 0,
    spaces: policy.chat_images_workspaces.map(id => ({ id, name: typeof names[id] === 'string' ? names[id] : '' })),
  }
}

export function accessChanged(policy: FilePolicy, draft: ImageAccess) {
  const ids = new Set(policy.chat_images_workspaces)
  if (policy.chat_images_enabled !== draft.enabled || draft.restricted !== (ids.size > 0)) return true
  return draft.restricted && (draft.spaces.length !== ids.size || draft.spaces.some(space => !ids.has(space.id)))
}

export function scopeError(draft: ImageAccess) {
  if (!draft.restricted) return ''
  if (!draft.spaces.length) return '请至少选择一个工作空间，或改为全部工作空间。'
  if (draft.spaces.length > limit) return '最多可指定 500 个工作空间，请移除多余的工作空间。'
  return ''
}

function Results({ keyword, page, setPage, spaces, toggle }: {
  keyword: string
  page: number
  setPage: (page: number) => void
  spaces: FileWorkspace[]
  toggle: (workspace: FileWorkspace) => void
}) {
  const load = useCallback((signal: AbortSignal) => workspaces(signal, { keyword, page }), [keyword, page])
  const { value, error, retry } = useResource(load, 220)
  if (error) return <div><Message>{error}</Message><button type="button" onClick={retry}>重新搜索</button></div>
  if (!value) return <small role="status">正在搜索…</small>
  const selected = new Set(spaces.map(item => item.id))
  return <>
    {value.items.length ? <div className="space-list" role="group" aria-label="工作空间搜索结果">
      {value.items.map(({ id, name }) => {
        const active = selected.has(id)
        return <button key={id} type="button" className="plain" aria-pressed={active} title={name || id}
          disabled={!active && spaces.length >= limit} onClick={() => toggle({ id, name })}>
          <span><strong>{name || '未命名工作空间'}</strong><small>ID {id}</small></span>
          {active ? <Check size={16} /> : <Plus size={16} />}
        </button>
      })}
    </div> : <small role="status">没有匹配的工作空间</small>}
    {(page > 1 || value.total > pageSize) && <div className="pages">
      <button type="button" aria-label="上一页工作空间" disabled={page === 1} onClick={() => setPage(page - 1)}><ChevronLeft size={16} /></button>
      {page} / {Math.max(page, Math.ceil(value.total / pageSize))}
      <button type="button" aria-label="下一页工作空间" disabled={page * pageSize >= value.total} onClick={() => setPage(page + 1)}><ChevronRight size={16} /></button>
    </div>}
  </>
}

function WorkspaceSelection({ draft, change }: { draft: ImageAccess; change: (value: ImageAccess) => void }) {
  const [text, setText] = useState('')
  const [page, setPage] = useState(1)
  const search = useRef<HTMLInputElement>(null)
  const keyword = text.trim()
  const { spaces } = draft
  const error = scopeError(draft)

  function toggle(space: FileWorkspace) {
    const selected = spaces.some(item => item.id === space.id)
    if (!selected && spaces.length >= limit) return
    change({ ...draft, spaces: selected ? spaces.filter(item => item.id !== space.id) : [...spaces, space] })
  }

  return <div className="image-spaces">
    <input ref={search} type="search" maxLength={255} aria-label="搜索工作空间" placeholder="搜索工作空间名称或完整 ID"
      value={text} onChange={event => { setText(event.target.value); setPage(1) }}
      onKeyDown={event => { if (event.key === 'Enter' && !event.nativeEvent.isComposing) event.preventDefault() }} />
    {keyword && <Results key={keyword + '/' + page} keyword={keyword} page={page} spaces={spaces} toggle={toggle}
      setPage={next => { search.current?.focus(); setPage(next) }} />}
    {error && <Message>{error}</Message>}
    {!!spaces.length && <>
      <small role="status">已选 {spaces.length} / {limit} 个工作空间</small>
      <div className="image-selections" role="group" aria-label="已选择的工作空间">
        {spaces.map(space => <button key={space.id} type="button"
          aria-label={'移除工作空间 ' + space.id} title={space.name || space.id}
          onClick={() => { toggle(space); search.current?.focus() }}>
          <span>{space.name && <strong>{space.name}</strong>}ID {space.id}</span><X size={14} />
        </button>)}
      </div>
    </>}
  </div>
}

export function ImageAccessFields({ source, draft, change }: {
  source: FilePolicy['chat_images_source']
  draft: ImageAccess
  change: (value: ImageAccess) => void
}) {
  return <>
    <p>{source === 'environment' ? '当前沿用环境变量。修改开关或适用范围并保存后，将由后台管理。' : '开关和适用范围由后台管理。'}保存后立即生效，无需重启。</p>
    <Toggle title="启用图片和文件输入" id="chat-images-enabled" value={draft.enabled}
      hint="广场、调试和外部 API 均可上传文件。模型按需调用工具读取，上传成功不代表格式可解析。应用需配置接收相应附件并发布。关闭后停止接收新附件，已有附件仍按保留期限清理。"
      change={enabled => change({ ...draft, enabled })} />
    <div className="image-scope" id="chat-images-scope" tabIndex={-1}>
      <div className="image-scope-heading">
        <strong>附件适用范围</strong>
        <div className="choices" role="group" aria-label="附件适用范围">
          <button type="button" aria-pressed={!draft.restricted} onClick={() => change({ ...draft, restricted: false })}>全部工作空间</button>
          <button type="button" aria-pressed={draft.restricted} onClick={() => change({ ...draft, restricted: true })}>指定工作空间</button>
        </div>
      </div>
      {draft.restricted && <WorkspaceSelection draft={draft} change={change} />}
    </div>
  </>
}
